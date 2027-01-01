// Author: Sunil Jain, 2026-10-28 — Register protected spreadsheet preview alongside existing planning APIs.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/agie/interviewer"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/crypto"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/topology"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/wal"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/web"
	"github.com/cyberinq/agiparel/services/edge-daemon/internal/workerhelp"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/attachment"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/cutting"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/dbsmith"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/docscribe"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/logicweaver"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/ocr"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/onboarding"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/packing"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/sewing"
	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/stores"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type ModuleRegistry struct {
	enabled map[string]bool
}

func NewModuleRegistry(raw string) *ModuleRegistry {
	m := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			m[trimmed] = true
		}
	}
	return &ModuleRegistry{enabled: m}
}

func (m *ModuleRegistry) IsEnabled(mod string) bool {
	return m.enabled[mod]
}

type EdgeServer struct {
	browser        *workforceBrowser
	modules        *ModuleRegistry
	ledger         *crypto.MerkleLedger
	attachment     *attachment.AttachmentEngine
	stores         *stores.StoresEngine
	spatialTwin    *topology.SpatialTwin
	wal            *wal.LocalWAL
	db             *sql.DB
	secretKey      string
	packingMu      sync.Mutex
	activePackings map[int]*packing.CartonPackingSession
	uploadMu       sync.Mutex
	ocrMu          sync.Mutex
	activeOCRSess  map[string]*ocr.SignOffSession
	interviewer    *interviewer.InterviewerEngine
	stagedCfg      *interviewer.CandidateConfig
	cfgMu          sync.Mutex
	activeConfig   map[string]interface{}
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "18530"
	}

	secret := os.Getenv("LEDGER_SECRET")
	if secret == "" {
		log.Fatal("FATAL: LEDGER_SECRET environment variable must be set")
	}

	walPath := os.Getenv("WAL_PATH")
	if walPath == "" {
		walPath = "./data/wal/events.wal"
	}

	localWAL, err := wal.Open(walPath)
	if err != nil {
		log.Fatalf("Fatal: failed to initialize local WAL at %s: %v", walPath, err)
	}
	defer localWAL.Close()

	ledger := crypto.NewMerkleLedger([]byte(secret))
	records, err := localWAL.ReplayAll()
	if err != nil {
		log.Printf("Warning: failed to replay WAL: %v", err)
	} else {
		var auditEvents []crypto.AuditEvent
		for _, rec := range records {
			if rec.Type == "LEDGER_EVENT" {
				var ev crypto.AuditEvent
				if err := json.Unmarshal(rec.Payload, &ev); err == nil {
					auditEvents = append(auditEvents, ev)
				}
			}
		}
		ledger.Hydrate(auditEvents)
		log.Printf("Hydrated ledger to index %d (hash: %s)", ledger.GetCurrentIndex(), ledger.GetLatestHash())
	}

	enabledMods := os.Getenv("ENABLED_MODULES")
	if enabledMods == "" {
		enabledMods = "mod_stores,mod_cutting,mod_sewing,mod_packing,mod_ocr"
	}
	modules := NewModuleRegistry(enabledMods)
	log.Printf("Active modular engines: %s", enabledMods)

	storesEng := stores.NewStoresEngine()
	// Author: Sunil Jain, 2026-10-26 — Never synthesize factory inventory at production startup.
	if os.Getenv("AGIPAREL_ENVIRONMENT") == "development" && os.Getenv("AGIPAREL_DEMO_SEED") == "true" {
		storesEng.RegisterRoll(stores.RollStock{
			RollID:          "ROLL-007",
			OriginalLengthM: 59.0,
			RemainingLength: 59.0,
			ReservedOrderID: "MK6574J9",
			ReservedCutNo:   1,
			Status:          "RESERVED",
		})
	}

	dbURL := os.Getenv("DATABASE_URL")
	var db *sql.DB
	if dbURL != "" {
		db, err = sql.Open("pgx", dbURL)
		if err != nil {
			log.Printf("Notice: Core database unreachable (%v). Air-gapped fallback.", err)
		} else {
			db.SetMaxOpenConns(25)
			db.SetMaxIdleConns(5)
			// Development-only: the document store can accept uploads before the
			// operator's factory tenant has been registered. Resolve this at startup,
			// not after the first order encounters a foreign-key failure.
			if os.Getenv("ENV") == "development" {
				bootstrapCtx, bootstrapCancel := context.WithTimeout(context.Background(), 10*time.Second)
				bootstrapErr := ensureDevelopmentOperatorTenant(bootstrapCtx, db)
				bootstrapCancel()
				if bootstrapErr != nil {
					// Other offline-capable modules must remain usable; draft writes
					// continue to fail closed until the factory account is configured.
					log.Printf("Warning: development factory identity unavailable; buyer-order staging is blocked: %v", bootstrapErr)
				}
			}
		}
	}

	twin := topology.NewSpatialTwin()

	// Author: Sunil Jain, 2026-10-26 — Demo context must not become real factory truth.
	defaultCfg := map[string]interface{}{
		"plant_name":    os.Getenv("AGIPAREL_PLANT_NAME"),
		"unit_code":     os.Getenv("AGIPAREL_UNIT_CODE"),
		"pilot_line":    "",
		"style_code":    "",
		"po_number":     "",
		"target_qty":    0,
		"configured_at": time.Now().UTC().UnixMilli(),
	}

	server := &EdgeServer{
		modules:        modules,
		ledger:         ledger,
		attachment:     attachment.NewAttachmentEngine(),
		stores:         storesEng,
		spatialTwin:    twin,
		wal:            localWAL,
		db:             db,
		secretKey:      secret,
		interviewer:    interviewer.NewInterviewerEngine(),
		activeConfig:   defaultCfg,
		activePackings: make(map[int]*packing.CartonPackingSession),
		activeOCRSess:  make(map[string]*ocr.SignOffSession),
	}

	mux := http.NewServeMux()
	server.browser = newWorkforceBrowser(server)
	if os.Getenv("AGIPAREL_WORKFORCE_BROWSER_ENABLED") == "true" && !server.browser.enabled {
		log.Print("[workforce-browser-v16] disabled (fail closed): missing prerequisites or invalid SSO configuration")
	}
	registerWorkforceBrowserRoutes(mux, server.browser)
	registerWorkforceChapterRoutes(mux, server)
	registerCommissioningRoutes(mux, server)
	registerOperatorStationRoutes(mux, server)
	registerWIPExceptionRoutes(mux, server)
	registerPieceHoldRoutes(mux, server)
	registerSewPieceRoutes(mux, server)
	registerJobworkRoutes(mux, server)
	registerJobworkReconciliationRoutes(mux, server)
	registerVendorAckRoutesV30(mux, server)
	registerFabricShrinkageRoutesV30(mux, server)
	registerJobworkDispositionRoutesV31(mux, server)
	registerFabricShrinkageReadinessRoutesV31(mux, server)
	registerFactoryEvidenceRoutesV32(mux, server)
	registerFactoryReleaseRoutesV33(mux, server)
	registerDockRoutesV34(mux, server)
	registerDockExternalRoutesV35(mux, server)
	registerRFIDAndDossierRoutesV51(mux, server)
	registerCostingAndShopfloorRoutesV52(mux, server)
	registerCostingP1P2AndCEOSyncRoutesV53(mux, server)
	ceoRedirect := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		http.Redirect(w, r, "/static/ceo_dashboard.html", http.StatusFound)
	}
	mux.HandleFunc("/ceo", ceoRedirect)
	mux.HandleFunc("/ceo-dashboard", ceoRedirect)
	mux.HandleFunc("/costing", handleCostingRedirect)
	// Public routes are isolated; every other route requires operator access.
	registerPublicPortal(mux)
	registerPublicAccountRoutes(mux, server.browser)
	registerEngineerOpsRoutes(mux, server)

	mux.HandleFunc("/healthz", server.handleHealth)
	mux.HandleFunc("/api/v1/modules", server.handleGetModules)
	mux.HandleFunc("/api/v1/ledger/append", server.handleLedgerAppend)
	mux.HandleFunc("/api/v1/ledger/latest", server.handleLedgerLatest)
	mux.HandleFunc("/api/v1/ledger/verify", server.handleLedgerVerify)
	mux.HandleFunc("/api/v1/agie/chat", server.handleAgieChat)
	mux.HandleFunc("/api/v1/agie/manual", server.handleAgieManual)
	mux.HandleFunc("/api/v1/agie/capabilities", server.handleAgieCapabilities)
	mux.HandleFunc("/api/v1/agie/confirm", server.handleAgieConfirm)
	mux.HandleFunc("/api/v1/issues", server.handleGetIssues)
	mux.HandleFunc("/api/v1/config", server.handleGetConfig)
	mux.HandleFunc("/api/v1/onboarding/template.csv", server.handleOnboardingTemplate)
	mux.HandleFunc("/api/v1/onboarding/upload", server.handleOnboardingUpload)
	mux.HandleFunc("/api/v1/plant/overview", server.handlePlantOverview)
	mux.HandleFunc("/api/v1/issues/resolve", server.handleResolveIssue)
	// Gate 06.5-A: universal original-file intake, isolated worker and reviewed evidence.
	// Factory first: progressive, explicitly reviewed factory discovery (Gate 06.5-B1).
	mux.HandleFunc("/factory-setup", server.handleFactorySetup)
	mux.HandleFunc("/api/v1/factory-onboarding", server.handleFactoryDiscovery)
	mux.HandleFunc("/api/v1/factory-onboarding/facts", server.handleFactoryFact)
	// Gate 06.5-B2: source-anchored proposals, explicit review, no operational writes.
	mux.HandleFunc("/api/v1/factory-onboarding/candidates", server.handleFactoryCandidates)
	mux.HandleFunc("/api/v1/factory-onboarding/candidates/scan", server.handleFactoryCandidateScan)
	mux.HandleFunc("/api/v1/factory-onboarding/candidates/review", server.handleFactoryCandidateReview)
	mux.HandleFunc("/api/v1/factory-onboarding/reconcile-all", server.handleFactoryReconcileAll)
	// Gate 06.5-B5: field-by-field reviews and atomic document-level reference snapshots.
	mux.HandleFunc("/api/v1/factory-onboarding/approvals", server.handleFactoryApprovalList)
	mux.HandleFunc("/api/v1/factory-onboarding/approvals/pending", server.handleFactoryApprovalPending)
	mux.HandleFunc("/api/v1/factory-onboarding/approvals/review", server.handleFactoryApprovalReview)
	mux.HandleFunc("/api/v1/factory-onboarding/approvals/submit", server.handleFactoryApprovalSubmit)
	mux.HandleFunc("/api/v1/factory-onboarding/proposed-register", server.handleFactoryRegisterProposals)
	mux.HandleFunc("/api/v1/factory-onboarding/draft-masters", server.handleFactoryDraftMasters)
	mux.HandleFunc("/api/v1/factory-onboarding/draft-masters/review", server.handleFactoryDraftReview)
	// Gate 06.5-B4: versioned, explicitly verified factory reference catalog.
	mux.HandleFunc("/api/v1/factory-onboarding/reference-masters", server.handleFactoryReferenceMasters)
	mux.HandleFunc("/api/v1/factory-onboarding/reference-masters/revise", server.handleFactoryReferenceRevision)
	mux.HandleFunc("/api/v1/document-triage", server.handleDocumentTriage)
	mux.HandleFunc("/documents", server.handleDocumentWorkspace)
	mux.HandleFunc("/api/v1/documents", server.handleDocuments)
	mux.HandleFunc("/api/v1/documents/uploads", server.handleDocumentUpload)
	mux.HandleFunc("/api/v1/documents/drawings", server.handleDocumentDrawings)
	mux.HandleFunc("/api/v1/documents/", server.handleDocumentDetail)
	// Batch 07A: tenant-scoped, append-only observed roll passports and read-only material ledger overview.
	mux.HandleFunc("/stores", server.handleStoresWorkspace)
	mux.HandleFunc("/api/v1/stores/passports", server.handleStoresPassports)
	mux.HandleFunc("/api/v1/stores/authority", server.handleStoresAuthority)
	// Batch 07B: read-only secure ledger status and immutable reconciliation requests.
	mux.HandleFunc("/api/v1/stores/reconciliation", server.handleStoresReconciliation)
	mux.HandleFunc("/api/v1/stores/reconciliation-requests", server.handleStoresReconciliationRequests)
	mux.HandleFunc("/api/v1/stores/reservations", server.handleStoresReservations)
	// Batch 07C: read-only admission readiness; signed stock promotion has its own API.
	mux.HandleFunc("/api/v1/stores/admissions", server.handleStoresAdmissions)
	// Batch 07D: buyer-PO/BOM to surplus-first tentative roll picks; NEVER reserve or issue here.
	mux.HandleFunc("/api/v1/stores/pick-proposals", server.handleStoresPickProposals)
	mux.HandleFunc("/api/v1/stores/control-tower", server.handleStoresControlTowerV62)
	mux.HandleFunc("/api/v1/stores/items", server.handleStoresItemsV62)
	mux.HandleFunc("/api/v1/stores/lots", server.handleStoresLotsV62)
	mux.HandleFunc("/api/v1/stores/purchase-orders", server.handleStoresPurchaseOrdersV62)
	mux.HandleFunc("/api/v1/stores/locks", server.handleStoresLocksV62)
	mux.HandleFunc("/api/v1/stores/exceptions", server.handleStoresExceptionsV62)
	mux.HandleFunc("/api/v1/integrations/erp/orders", server.handleIntegrationsERPV63)
	mux.HandleFunc("/api/v1/integrations/finance/ledger", server.handleIntegrationsFinanceV63)
	mux.HandleFunc("/api/v1/integrations/compliance/trade", server.handleIntegrationsComplianceV63)
	mux.HandleFunc("/api/v1/provenance/story", server.handleProvenanceStoryV63)
	// Blocks A-D (v64): Prospect/RFQ Negotiation & PO Diff, Morning Roll-Call & 5-Level Targets, Machine Breakdown Cascade, Real-Time Plan Tweaks
	mux.HandleFunc("/api/v1/costing/negotiations", server.handleCostingNegotiationsV64)
	mux.HandleFunc("/api/v1/costing/link-po-diff", server.handleCostingLinkPODiffV64)
	mux.HandleFunc("/api/v1/floor/attendance", server.handleFloorAttendanceV64)
	mux.HandleFunc("/api/v1/floor/machines/status", server.handleFloorMachinesStatusV64)
	mux.HandleFunc("/api/v1/floor/daily-plan", server.handleFloorDailyPlanV64)
	mux.HandleFunc("/api/v1/recommendations", server.handleRecommendationsV64)
	mux.HandleFunc("/api/v1/recommendations/generate", server.handleRecommendationsV64)
	mux.HandleFunc("/api/v1/recommendations/decide", server.handleRecommendationsV64)
	mux.HandleFunc("/api/v1/operators/efficiency", server.handleOperatorsEfficiencyV65)
	mux.HandleFunc("/api/v1/factory/operators", server.handleFactoryOperatorsV66)
	mux.HandleFunc("/api/v1/factory/machines", server.handleFactoryMachinesV66)
	mux.HandleFunc("/api/v1/factory/machines/repair-event", server.handleFactoryMachineRepairEventV66)
	mux.HandleFunc("/api/v1/factory/spare-parts", server.handleFactorySparePartsV66)
	mux.HandleFunc("/api/v1/qc/escalations", server.handleQCEscalationsV66)
	mux.HandleFunc("/api/v1/order-intake", server.handleOrderIntake)
	mux.HandleFunc("/api/v1/order-adjustments", server.handleOrderAdjustmentsV58)
	mux.HandleFunc("/api/v1/tabular-preview", server.handleTabularPreview)
	mux.HandleFunc("/api/v1/buyer-review", server.handleBuyerReview)
	mux.HandleFunc("/api/v1/buyer-review/work-draft", server.handleBuyerWorkDraft)
	mux.HandleFunc("/api/v1/po-staging", server.handlePOStagingV72)
	mux.HandleFunc("/api/v1/po-staging/approve", server.handlePOStagingApproveV72)
	mux.HandleFunc("/api/v1/po-staging/approved", server.handlePOApprovedListV72)
	mux.HandleFunc("/api/v1/po-field-registry", server.handlePOFieldRegistryV72)
	mux.HandleFunc("/api/v1/term-aliases", server.handleTermAliasesV72)
	mux.HandleFunc("/api/v1/operation-bulletin", server.handleOperationBulletinV59)
	mux.HandleFunc("/api/v1/operation-bulletin/balance", server.handleOperationBulletinBalanceV59)
	mux.HandleFunc("/api/v1/ob-master-library", server.handleOBMasterLibraryV61)
	mux.HandleFunc("/api/v1/rfid/ledger", server.handleRFIDLedgerV60)
	mux.HandleFunc("/api/v1/rfid/readers", server.handleRFIDReadersV67)
	mux.HandleFunc("/api/v1/rfid/line-tally", server.handleRFIDLineTallyV68)
	mux.HandleFunc("/api/v1/packing/matrix/calculate", server.handlePackingMatrixCalculateV68)
	mux.HandleFunc("/api/v1/planning/tna", server.handlePlanningTNAV68)
	mux.HandleFunc("/api/v1/cutting/relaxation-check", server.handleRelaxationCheckV68)
	mux.HandleFunc("/api/v1/cutting/bundle-dispute", server.handleBundleDisputeV68)
	mux.HandleFunc("/api/v1/costing/quote-contention", server.handleQuoteContentionV68)
	mux.HandleFunc("/api/v1/planning/capacity-hold-check", server.handleCapacityHoldCheckV68)
	mux.HandleFunc("/api/v1/operation-bulletin/plan-calc", server.handleOBPlanCalcV69)
	mux.HandleFunc("/api/v1/operation-bulletin/calendar-check", server.handleOBCalendarCheckV69)
	mux.HandleFunc("/api/v1/operation-bulletin/change-diff", server.handleOBChangeDiffV69)
	mux.HandleFunc("/api/v1/operation-bulletin/resource-schedule", server.handleOBResourceScheduleV69)
	mux.HandleFunc("/api/v1/operation-bulletin/sam-feedback", server.handleOBSAMFeedbackV69)
	mux.HandleFunc("/api/v1/operation-bulletin/checker-dhu", server.handleOBCheckerDHUV69)
	mux.HandleFunc("/api/v1/operation-bulletin/export-xlsx", server.handleOBExportXLSXV69)
	mux.HandleFunc("/api/v1/operation-bulletin/v69-meta", server.handleOBV69Meta)
	// Operation Bulletin PRD Complete Suite (v70)
	mux.HandleFunc("/api/v1/ob/session", server.handleOBSessionV70)
	mux.HandleFunc("/api/v1/ob/users", server.handleOBUsersV70)
	mux.HandleFunc("/api/v1/ob/audit", server.handleOBAuditTrailV70)
	mux.HandleFunc("/api/v1/ob/notifications", server.handleOBNotificationsV70)
	mux.HandleFunc("/api/v1/ob/masters", server.handleOBMastersRouterV70)
	mux.HandleFunc("/api/v1/ob/masters/", server.handleOBMastersRouterV70)
	mux.HandleFunc("/api/v1/ob/approval-inbox", server.handleOBApprovalInboxV70)
	mux.HandleFunc("/api/v1/ob/change-comparison", server.handleOBChangeComparisonV70)
	mux.HandleFunc("/api/v1/ob/line-calendar", server.handleOBLineCalendarV70)
	mux.HandleFunc("/api/v1/ob/absent-operator-suggestions", server.handleOBAbsentOperatorSuggestionsV70)
	mux.HandleFunc("/api/v1/ob/overrun", server.handleOBOverrunV70)
	mux.HandleFunc("/api/v1/ob/reader-events", server.handleOBReaderEventsV70)
	mux.HandleFunc("/api/v1/ob/external-downtime", server.handleOBExternalDowntimeBridgeV70)
	mux.HandleFunc("/api/v1/ob/checker/inspect", server.handleOBCheckerInspectV70)
	mux.HandleFunc("/api/v1/ob/alterations", server.handleOBAlterationsV70)
	mux.HandleFunc("/api/v1/ob/dhu", server.handleOBDHUSummaryV70)
	// Prepaid Points Ledger API (v73)
	mux.HandleFunc("/api/v1/billing/points", server.handleBillingPointsV73)
	mux.HandleFunc("/api/v1/billing/points/admission", server.handleBillingPointsAdmissionV73)
	mux.HandleFunc("/api/v1/billing/points/consume", server.handleBillingPointsConsumeV73)
	mux.HandleFunc("/api/v1/billing/points/topup", server.handleBillingPointsTopupV73)
	mux.HandleFunc("/api/v1/ob/live-production", server.handleOBLiveProductionV70)
	mux.HandleFunc("/api/v1/ob/po-styles", server.handleOBPOStylesV70)
	mux.HandleFunc("/api/v1/buyer-review/techpack-diff", server.handleTechPackDiffV68)
	mux.HandleFunc("/operation-bulletin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := web.GetOperationBulletinHTML()
		if err != nil {
			http.Error(w, "Operation bulletin unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/buyer-review", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := web.GetBuyerReviewHTML()
		if err != nil {
			http.Error(w, "Buyer review unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	// Batch 06: tenant-scoped, immutable, non-authoritative material what-if scenarios.
	mux.HandleFunc("/api/v1/material-scenario", server.handleMaterialScenario)
	mux.HandleFunc("/api/v1/material-scenario/prefill", server.handleMaterialScenarioPrefill)
	mux.HandleFunc("/api/v1/costing/factory-context", requireCEOOrApprover(server.handleCostingFactoryContext))
	mux.HandleFunc("/material-planning", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := web.GetMaterialPlanningHTML()
		if err != nil {
			http.Error(w, "Material planning unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/order-intake", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		data, err := web.GetOrderIntakeHTML()
		if err != nil {
			http.Error(w, "Order intake unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/api/v1/planning/assessment", server.handlePlanningAssessment)
	mux.HandleFunc("/api/v1/planning/upload-docs", server.handlePlanningUploadDocs)
	mux.HandleFunc("/api/v1/planning/readiness-questions", server.handlePlanningReadinessQuestions)
	mux.HandleFunc("/planning", func(w http.ResponseWriter, r *http.Request) {
		data, err := web.GetOnboardingHTML()
		if err != nil {
			http.Error(w, "Planning view not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/api/v1/planning/quick-fix", server.handlePlanningQuickFix)
	mux.HandleFunc("/api/v1/planning/approve", server.handlePlanningApprove)
	mux.HandleFunc("/api/v1/planning/email", server.handlePlanningEmail)
	// Batch 08A: append-only source-linked marker/lay and classic bundle drafts.
	mux.HandleFunc("/api/v1/cutting/lay-drafts", server.handleCuttingLayDrafts)
	mux.HandleFunc("/api/v1/cutting/spreads", server.handleCuttingSpreads)
	mux.HandleFunc("/api/v1/cutting/reader-events", server.handleCuttingReaderEvent)
	mux.HandleFunc("/api/v1/cutting/release-status", server.handleCuttingReleaseStatus)
	mux.HandleFunc("/api/v1/cutting/optimize-geometry", server.handleCuttingOptimizeGeometry)
	// Author: Sunil Jain, 2026-11-11 — Native SOP-2 advisory and frozen-policy preview.
	registerCuttingSOP2Routes(mux, server)
	registerEntitlementRoutes(mux)
	registerWorkbenchRoutesV56(mux, server)
	mux.HandleFunc("/cutting", func(w http.ResponseWriter, r *http.Request) {
		data, err := web.GetCuttingViewHTML()
		if err != nil {
			http.Error(w, "Cutting view not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})

	if modules.IsEnabled("mod_stores") {
		mux.HandleFunc("/api/v1/stores/indent-check", server.handleStoresIndentCheck)
		// V5: retire the legacy demo endpoint. No environment flag can
		// re-enable self-asserted two-witness material issuance.
		mux.HandleFunc("/api/v1/stores/issue-double-witness", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "ERR_LEGACY_ISSUE_RETIRED", http.StatusGone)
		})
		// Production commands stay fail-closed until IdP, DB and signed lease exist.
		registerMaterialRoutes(mux, db)
	}
	if modules.IsEnabled("mod_cutting") {
		mux.HandleFunc("/api/v1/cutting/plan-target", server.handleCuttingPlanTarget)
		mux.HandleFunc("/api/v1/cutting/lay-roll", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "ERR_LEGACY_SIMULATED_LAY_RETIRED; use /api/v1/cutting/lay-drafts (PROPOSED_HOLD)", http.StatusGone)
		})
	}
	if modules.IsEnabled("mod_sewing") {
		registerSewProdRoutes(mux, server)
		registerGenProductionRoutes(mux, server)
		registerF32Routes(mux, server)
		registerWIPRoutes(mux, server)
		registerQCProdRoutes(mux, server)
		registerGarmentQCRoutes(mux, server)
		registerCartonGenealogyRoutes(mux, server)
		// Packing staging reads Chapter 06/07 evidence, and never enables legacy carton actions.
		registerPackProdRoutes(mux, server)
		registerIntelProdRoutes(mux, server)
		mux.HandleFunc("/intelligence", serveIntelSimulation)
	}
	if modules.IsEnabled("mod_sewing") {
		mux.HandleFunc("/api/v1/sewing/sim/catalog", server.handleSewSimCatalog)
		mux.HandleFunc("/api/v1/sewing/sim/operations", server.handleSewSimOperations)
		mux.HandleFunc("/api/v1/sewing/sim/scan", server.handleSewSimScan)
		mux.HandleFunc("/api/v1/sewing/sim/command", server.handleSewSimCommand)
		mux.HandleFunc("/api/v1/sewing/sim/status", server.handleSewSimStatus)
		mux.HandleFunc("/sewing", serveSewSimulation)
		mux.HandleFunc("/api/v1/sewing/bind-tag", server.handleSewingBindTag)
		mux.HandleFunc("/api/v1/sewing/validate-pair", server.handleSewingValidatePair)
		mux.HandleFunc("/api/v1/sewing/register-rule", server.handleSewingRegisterRule)
	}
	// Batch 10A/B: development-only garment-level QC & finishing rehearsal.
	if modules.IsEnabled("mod_sewing") {
		mux.HandleFunc("/api/v1/quality/sim/catalog", server.handleQCSimCatalog)
		mux.HandleFunc("/api/v1/quality/sim/route", server.handleQCSimRoute)
		mux.HandleFunc("/api/v1/quality/sim/event", server.handleQCSimEvent)
		mux.HandleFunc("/quality", serveQCSimulation)
	}
	if modules.IsEnabled("mod_packing") {
		mux.HandleFunc("/api/v1/packing/sim/catalog", server.handlePackSimCatalog)
		mux.HandleFunc("/api/v1/packing/sim/event", server.handlePackSimEvent)
		mux.HandleFunc("/packing", servePackSimulation)
	}
	// Batch 12A/B: source-derived, rehearsal-only factory intelligence.
	if modules.IsEnabled("mod_sewing") && modules.IsEnabled("mod_packing") {
		mux.HandleFunc("/api/v1/intelligence/sim/catalog", server.handleIntelSimCatalog)
		mux.HandleFunc("/api/v1/intelligence/sim/report", server.handleIntelSimReport)
		mux.HandleFunc("/api/v1/intelligence/sim/capture", server.handleIntelSimCapture)
		mux.HandleFunc("/api/v1/intelligence/sim/snapshots", server.handleIntelSimSnapshots)
	}
	if modules.IsEnabled("mod_packing") {
		mux.HandleFunc("/api/v1/packing/session/start", server.handlePackingStart)
		mux.HandleFunc("/api/v1/packing/session/scan", server.handlePackingScan)
		mux.HandleFunc("/api/v1/packing/session/seal", server.handlePackingSeal)
	}
	if modules.IsEnabled("mod_ocr") {
		mux.HandleFunc("/api/v1/ocr/reconcile", server.handleOCRReconcile)
		mux.HandleFunc("/api/v1/ocr/sign", server.handleOCRSign)
		mux.HandleFunc("/api/v1/ocr/seal", server.handleOCRSeal)
	}

	mux.HandleFunc("/api/v1/topology/devices", server.handleGetTopologyDevices)

	mux.HandleFunc("/plant", func(w http.ResponseWriter, r *http.Request) {
		data, err := web.GetPlantViewHTML()
		if err != nil {
			http.Error(w, "View not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})

	staticHandler := http.StripPrefix("/static/", web.StaticHandler())
	mux.HandleFunc("/static/", func(w http.ResponseWriter, r *http.Request) {
		staticHandler.ServeHTTP(w, r)
	})

	// Retire the old browser-only stopwatch that generated phantom tags and counters.
	mux.HandleFunc("/sew01", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/sewing", http.StatusTemporaryRedirect)
	})

	mux.HandleFunc("/onboarding", func(w http.ResponseWriter, r *http.Request) {
		data, err := web.GetOnboardingHTML()
		if err != nil {
			http.Error(w, "Onboarding view not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})

	httpServer := &http.Server{
		Addr:         os.Getenv("AGIPAREL_BIND_HOST") + ":" + port,
		Handler:      configuredOperatorGate(mux),
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 240 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("plant-edge-os kernel running on :%s", port)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	<-stop
	log.Println("Shutting down plant-edge-os...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if db != nil {
		_ = db.Close()
	}
	_ = httpServer.Shutdown(ctx)
	log.Println("plant-edge-os cleanly stopped.")
}

func (s *EdgeServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":          "UP",
		"node":            "plant-edge-os",
		"wal_synced":      true,
		"enabled_modules": s.modules.enabled,
	})
}

func (s *EdgeServer) handleGetModules(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.modules.enabled)
}

type AppendRequest struct {
	StationID  string `json:"station_id"`
	OperatorID string `json:"operator_id"`
	EventType  string `json:"event_type"`
	Payload    string `json:"payload"`
}

// Author: Sunil Jain, CyberinQ LLC
func (s *EdgeServer) handleLedgerAppend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req AppendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if req.EventType == "CYCLE_DONE" {
		var p struct {
			SAM         float64 `json:"sam"`
			ActualSec   float64 `json:"actual_sec"`
			OpActiveSec float64 `json:"op_active_sec"`
		}
		if err := json.Unmarshal([]byte(req.Payload), &p); err == nil && p.SAM > 0 {
			measuredSec := p.OpActiveSec
			if measuredSec <= 0 {
				measuredSec = p.ActualSec
			}
			now := time.Now().UTC()
			dwellRes, err := sewing.ValidateCycleDwell(sewing.CycleSubmission{
				StationID:      req.StationID,
				OperatorID:     req.OperatorID,
				OperationID:    "SEW_CYCLE",
				FactorySAMMin:  p.SAM / 60.0,
				CycleStartedAt: now.Add(-time.Duration(measuredSec * float64(time.Second))),
				SubmittedAt:    now,
			})
			if err != nil || !dwellRes.IsValid {
				http.Error(w, dwellRes.Reason, http.StatusConflict)
				return
			}
		}
	}

	event, err := s.ledger.AppendEvent(req.StationID, req.OperatorID, req.EventType, req.Payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	evBytes, _ := json.Marshal(event)
	_, _ = s.wal.Append("LEDGER_EVENT", evBytes)

	if s.db != nil && (req.EventType == "CYCLE_DONE" || req.EventType == "DEFECT_TAG" || req.EventType == "ANDON_CALL") {
		loc, err := time.LoadLocation("Asia/Kolkata")
		if err != nil {
			loc = time.FixedZone("IST", 5*3600+1800)
		}
		currHour := time.Now().In(loc).Hour()
		hourWindow := (currHour - 8) + 1
		if hourWindow < 1 {
			hourWindow = 1
		} else if hourWindow > 16 {
			hourWindow = 16
		}

		s.cfgMu.Lock()
		tenantID, _ := s.activeConfig["tenant_id"].(string)
		lineID, _ := s.activeConfig["pilot_line"].(string)
		s.cfgMu.Unlock()
		if tenantID == "" {
			tenantID = "TENANT_DEFAULT"
		}
		if lineID == "" {
			lineID = "Line 14"
		}

		initActual, initDefect, initAndon := 1, 0, 0
		colToIncrement := "actual_units = hourly_line_metrics.actual_units + 1"
		switch req.EventType {
		case "DEFECT_TAG":
			initActual, initDefect, initAndon = 0, 1, 0
			colToIncrement = "defect_units = hourly_line_metrics.defect_units + 1"
		case "ANDON_CALL":
			initActual, initDefect, initAndon = 0, 0, 5
			colToIncrement = "andon_downtime_minutes = hourly_line_metrics.andon_downtime_minutes + 5"
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		tx, txErr := s.db.BeginTx(ctx, nil)
		if txErr == nil {
			_, _ = tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID)
			query := fmt.Sprintf(`
				INSERT INTO hourly_line_metrics (tenant_id, line_id, shift_date, hour_window, target_units, actual_units, defect_units, andon_downtime_minutes)
				VALUES ($1, $2, (CURRENT_TIMESTAMP AT TIME ZONE 'Asia/Kolkata')::date, $3, 75, $4, $5, $6)
				ON CONFLICT (tenant_id, line_id, shift_date, hour_window) DO UPDATE SET %s;
			`, colToIncrement)
			if _, dbErr := tx.ExecContext(ctx, query, tenantID, lineID, hourWindow, initActual, initDefect, initAndon); dbErr != nil {
				log.Printf("Warning: failed to update hourly_line_metrics: %v", dbErr)
				_ = tx.Rollback()
			} else {
				_ = tx.Commit()
			}
		}
		cancel()
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(event)
}

func (s *EdgeServer) handleLedgerVerify(w http.ResponseWriter, r *http.Request) {
	records, err := s.wal.ReplayAll()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to replay WAL: %v", err), http.StatusInternalServerError)
		return
	}

	tempLedger := crypto.NewMerkleLedger([]byte(s.secretKey))
	var auditEvents []crypto.AuditEvent
	for _, rec := range records {
		if rec.Type == "LEDGER_EVENT" {
			var ev crypto.AuditEvent
			if err := json.Unmarshal(rec.Payload, &ev); err == nil {
				auditEvents = append(auditEvents, ev)
			}
		}
	}
	tempLedger.Hydrate(auditEvents)

	chainValid, verifyErr := tempLedger.VerifyChain()
	isValid := chainValid && verifyErr == nil && (tempLedger.GetLatestHash() == s.ledger.GetLatestHash())

	resp := map[string]interface{}{
		"verified":     isValid,
		"total_events": tempLedger.GetCurrentIndex(),
		"current_hash": s.ledger.GetLatestHash(),
		"audited_hash": tempLedger.GetLatestHash(),
	}
	if verifyErr != nil {
		resp["error"] = verifyErr.Error()
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *EdgeServer) handleLedgerLatest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"latest_hash": s.ledger.GetLatestHash(),
	})
}

type IndentCheckRequest struct {
	SKU            string  `json:"sku"`
	BOMRequiredQty float64 `json:"bom_required_qty"`
	UnreservedQty  float64 `json:"unreserved_qty"`
}

func (s *EdgeServer) handleStoresIndentCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req IndentCheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	calc, err := stores.EvaluateIndent(stores.IndentRequest{SKU: req.SKU, BOMRequiredQty: req.BOMRequiredQty, UnreservedQty: req.UnreservedQty})
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	// Caller-provided unreserved stock is NOT an authoritative procurement gate.
	w.Header().Set("X-Agiparel-Authority", "ADVISORY_ONLY")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(calc)
}

type DoubleWitnessIssueRequest struct {
	RollID        string  `json:"roll_id"`
	OrderID       string  `json:"order_id"`
	CutNo         int     `json:"cut_no"`
	IssuedLengthM float64 `json:"issued_length_m"`
	IssuerID      string  `json:"issuer_id"`
	RecipientID   string  `json:"recipient_id"`
}

func (s *EdgeServer) handleStoresIssueDoubleWitness(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Author: Sunil Jain, 2026-10-26 — Fail closed until independent witness authentication
	// and the durable inventory transaction are wired. Legacy string IDs are NOT proof.
	if os.Getenv("AGIPAREL_ENVIRONMENT") != "development" ||
		os.Getenv("AGIPAREL_DEMO_ALLOW_UNAUTHENTICATED_ISSUANCE") != "true" {
		http.Error(w, "ERR_ISSUANCE_DISABLED: Authenticated dual-witness durable issuance is not enabled", http.StatusServiceUnavailable)
		return
	}
	var req DoubleWitnessIssueRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	record, err := s.stores.DoubleWitnessIssue(
		req.RollID, req.OrderID, req.CutNo, req.IssuedLengthM,
		req.IssuerID, req.RecipientID, s.secretKey,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(record)
}

type CutPlanTargetRequest struct {
	OrderID     string `json:"order_id"`
	SizeVariant string `json:"size_variant"`
	OrderQty    int    `json:"order_qty"`
}

func (s *EdgeServer) handleCuttingPlanTarget(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req CutPlanTargetRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	target, err := cutting.CalculateCutTarget(req.OrderID, req.SizeVariant, req.OrderQty)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(target)
}

type LayRollRequest struct {
	RollID        string  `json:"roll_id"`
	OrderID       string  `json:"order_id"`
	CutNo         int     `json:"cut_no"`
	LayStart      int     `json:"lay_start"`
	LayEnd        int     `json:"lay_end"`
	EndBitLengthM float64 `json:"end_bit_length_m"`
}

func (s *EdgeServer) handleCuttingLayRoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req LayRollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	record, err := cutting.EvaluateEndBitDisposition(
		req.RollID, req.OrderID, req.CutNo, req.LayStart, req.LayEnd, req.EndBitLengthM,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(record)
}

type BindTagRequest struct {
	NFCUID string                   `json:"nfc_uid"`
	Node   attachment.SubBundleNode `json:"node"`
}

func (s *EdgeServer) handleSewingBindTag(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req BindTagRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	s.attachment.BindTag(req.NFCUID, req.Node)
	w.WriteHeader(http.StatusCreated)
}

type ValidatePairRequest struct {
	StyleID   string `json:"style_id"`
	SourceNFC string `json:"source_nfc"`
	TargetNFC string `json:"target_nfc"`
}

func (s *EdgeServer) handleSewingValidatePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req ValidatePairRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	if err := s.attachment.ValidatePair(req.StyleID, req.SourceNFC, req.TargetNFC); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ACCEPT"})
}

type RegisterRuleRequest struct {
	StyleID        string `json:"style_id"`
	ParentPartCode string `json:"parent_part_code"`
	ChildPartCode  string `json:"child_part_code"`
}

func (s *EdgeServer) handleSewingRegisterRule(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req RegisterRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	s.attachment.RegisterRule(req.StyleID, req.ParentPartCode, req.ChildPartCode)
	w.WriteHeader(http.StatusOK)
}

type StartPackingRequest struct {
	BoxID            int                  `json:"box_id"`
	PackType         string               `json:"pack_type"`
	Slots            []*packing.RatioSlot `json:"slots"`
	ExpectedWeightKg float64              `json:"expected_weight_kg"`
	ToleranceKg      float64              `json:"tolerance_kg"`
}

func (s *EdgeServer) handlePackingStart(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("ENV") != "development" {
		http.Error(w, "ERR_LEGACY_PACKING_DEV_ONLY", http.StatusGone)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req StartPackingRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	s.packingMu.Lock()
	s.activePackings[req.BoxID] = packing.NewCartonPackingSession(
		req.BoxID, req.PackType, req.Slots, req.ExpectedWeightKg, req.ToleranceKg,
	)
	s.packingMu.Unlock()

	w.WriteHeader(http.StatusCreated)
}

type ScanUPCRequest struct {
	BoxID int    `json:"box_id"`
	UPC   string `json:"upc"`
}

func (s *EdgeServer) handlePackingScan(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("ENV") != "development" {
		http.Error(w, "ERR_LEGACY_PACKING_DEV_ONLY", http.StatusGone)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req ScanUPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	s.packingMu.Lock()
	sess, exists := s.activePackings[req.BoxID]
	s.packingMu.Unlock()

	if !exists {
		http.Error(w, "Box session not found", http.StatusNotFound)
		return
	}

	if err := sess.ScanItemUPC(req.UPC); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	w.WriteHeader(http.StatusOK)
}

type SealBoxRequest struct {
	BoxID          int     `json:"box_id"`
	MeasuredWeight float64 `json:"measured_weight_kg"`
}

func (s *EdgeServer) handlePackingSeal(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("ENV") != "development" {
		http.Error(w, "ERR_LEGACY_PACKING_DEV_ONLY", http.StatusGone)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req SealBoxRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	s.packingMu.Lock()
	sess, exists := s.activePackings[req.BoxID]
	s.packingMu.Unlock()

	if !exists {
		http.Error(w, "Box session not found", http.StatusNotFound)
		return
	}

	if err := sess.VerifyAndSeal(req.MeasuredWeight); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "SEALED"})
}

func ocrSessionKey(orderID string, cutNo int) string {
	if cutNo <= 0 {
		cutNo = 1
	}
	return fmt.Sprintf("%s:%d", orderID, cutNo)
}

type ReconcileRequest struct {
	OrderID         string             `json:"order_id"`
	CutNo           int                `json:"cut_no"`
	Breakdown       ocr.StageBreakdown `json:"breakdown"`
	VarianceComment string             `json:"variance_comment"`
}

func (s *EdgeServer) handleOCRReconcile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req ReconcileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	report, err := ocr.EvaluateConservation(req.OrderID, req.CutNo, req.Breakdown, req.VarianceComment)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	key := ocrSessionKey(req.OrderID, req.CutNo)
	s.ocrMu.Lock()
	s.activeOCRSess[key] = ocr.NewSignOffSession(report, s.secretKey)
	s.ocrMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(report)
}

type SignRequest struct {
	OrderID    string `json:"order_id"`
	CutNo      int    `json:"cut_no,omitempty"`
	Department string `json:"department"`
	SignerID   string `json:"signer_id"`
}

func (s *EdgeServer) handleOCRSign(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req SignRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	key := ocrSessionKey(req.OrderID, req.CutNo)
	s.ocrMu.Lock()
	sess, exists := s.activeOCRSess[key]
	s.ocrMu.Unlock()
	if !exists {
		http.Error(w, "Reconciliation session not initialized for order/cut", http.StatusNotFound)
		return
	}
	if err := sess.Sign(req.Department, req.SignerID); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "ACCEPTED",
		"department": req.Department,
		"signature":  sess.Signatures[req.Department],
	})
}

type SealRequest struct {
	OrderID string `json:"order_id"`
	CutNo   int    `json:"cut_no,omitempty"`
}

func (s *EdgeServer) handleOCRSeal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req SealRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	key := ocrSessionKey(req.OrderID, req.CutNo)
	s.ocrMu.Lock()
	sess, exists := s.activeOCRSess[key]
	s.ocrMu.Unlock()
	if !exists {
		http.Error(w, "Reconciliation session not initialized for order/cut", http.StatusNotFound)
		return
	}
	cert, err := sess.Seal()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(cert)
}

func (s *EdgeServer) handleGetTopologyDevices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.spatialTwin.GetDevices())
}

type AgieChatRequest struct {
	Mode     string                   `json:"mode"`
	Page     string                   `json:"page"`
	Messages []interviewer.LLMMessage `json:"messages"`
}

func (s *EdgeServer) handleAgieChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req AgieChatRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	// A browser must not be able to send forged system/tool messages to the model.
	if len(req.Messages) == 0 || len(req.Messages) > 12 || req.Messages[len(req.Messages)-1].Role != "user" {
		http.Error(w, "Please send a question", http.StatusBadRequest)
		return
	}
	for _, message := range req.Messages {
		if (message.Role != "user" && message.Role != "assistant") || len(message.Content) > 16000 || strings.TrimSpace(message.Content) == "" || len(message.ToolCalls) != 0 || message.ToolCallID != "" {
			http.Error(w, "Invalid conversation", http.StatusBadRequest)
			return
		}
	}

	// Author: Sunil Jain, 2026-11-12 — Resolve every exact quantity in a combined
	// question from tenant-scoped read-only SQL. A model must never guess counts.
	if intents := operationalIntents(req.Messages); len(intents) != 0 {
		replies := make([]string, 0, len(intents))
		for _, intent := range intents {
			reply, err := groundedOperationalReply(r.Context(), s.db, intent)
			if err != nil {
				log.Printf("[AGIE] Operational query %s failed: %v", intent, err)
				writeAgieServiceError(w, "records_unavailable", "Factory records are not available right now.")
				return
			}
			replies = append(replies, reply)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"reply": strings.Join(replies, "\n\n"), "source": "live_postgresql"})
		return
	}
	// A reviewed procedure is not a live factory fact. Answer it directly from
	// the complete bundled manual; this works even when Ollama or DB is offline.
	if workerhelp.IsFullManualRequest(lastAgieQuestion(req.Messages)) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"reply": workerhelp.FullText(), "source": "reviewed_worker_manual"})
		return
	}
	if chapter, ok := workerhelp.Match(lastAgieQuestion(req.Messages), req.Page); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"reply": workerhelp.Answer(chapter), "source": "reviewed_worker_manual"})
		return
	}
	if workerhelp.IsInstructionsQuestion(lastAgieQuestion(req.Messages)) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]string{"reply": workerhelp.Overview(), "source": "reviewed_worker_manual"})
		return
	}

	// Use the same tenant selected by Chapter 01 and document intake. The
	// interpreter must never fall back to the unrelated TENANT_DEFAULT scope.
	tenant, tenantErr := intakeTenant()
	if tenantErr != nil {
		writeAgieServiceError(w, "records_unavailable", "Factory tenant identity is unavailable.")
		return
	}
	reply, err := s.interviewer.Chat(r.Context(), s.db, req.Messages, tenant)
	if err != nil {
		log.Printf("[AGIE] Chat backend failed: %v", err)
		writeAgieServiceError(w, "model_unavailable", "Aggie's AI model is unavailable. No answer was invented.")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"reply": reply})
}

// Author: Sunil Jain, 2026-10-28 — Return safe, actionable chat errors.
// Distinguish a missing model from an unavailable factory record service.
func writeAgieServiceError(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "error": message})
}

type ConfirmRequest struct {
	CandidateConfig interviewer.CandidateConfig `json:"candidate_config"`
	ConfirmedBy     string                      `json:"confirmed_by"`
	ConfirmationPIN string                      `json:"confirmation_pin"`
}

func (s *EdgeServer) handleAgieConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req ConfirmRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if req.ConfirmationPIN == "" || req.ConfirmedBy == "" {
		http.Error(w, "ERR_UNCONFIRMED: Human approval signature required before code/schema updates", http.StatusBadRequest)
		return
	}
	managerPIN := strings.TrimSpace(os.Getenv("MANAGER_PIN"))
	if managerPIN == "" || !sameSecret(managerPIN, req.ConfirmationPIN) {
		http.Error(w, "ERR_INVALID_MANAGER_PIN: Manager PIN not configured or invalid", http.StatusForbidden)
		return
	}
	if len(req.CandidateConfig.Lines) == 0 {
		http.Error(w, "ERR_INVALID_CONFIG: At least one line specification is required", http.StatusBadRequest)
		return
	}

	smith := dbsmith.NewDBSmithEngine(req.CandidateConfig.TenantID)
	migrationSQL, err := smith.GenerateSafeMigration(dbsmith.CustomFieldRequest{
		EntityName: "store_rolls",
		FieldName:  "custom_intake_batch",
		FieldType:  "VARCHAR(64)",
		IsNullable: true,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	weaver := logicweaver.NewLogicWeaverEngine(req.CandidateConfig.TenantID)
	rule, _ := weaver.CompileRule("RULE-M01", "DWELL", "Enforce 40% SAM dwell floor", "KK524867", 36, 14)

	scribe := docscribe.NewDocScribeEngine(req.CandidateConfig.TenantID)
	manual, _ := scribe.GeneratePlainEnglishManual("LINE14_ST01", "HEM_FOLD", "HI")

	cfgPath := "services/edge-daemon/internal/web/static/config.json"
	if cfgFile, err := os.Create(cfgPath); err == nil {
		_ = json.NewEncoder(cfgFile).Encode(req.CandidateConfig)
		cfgFile.Close()
	}

	s.cfgMu.Lock()
	s.activeConfig = map[string]interface{}{
		"plant_name":    req.CandidateConfig.FactoryName,
		"unit_code":     req.CandidateConfig.UnitNumber,
		"pilot_line":    req.CandidateConfig.Lines[0].DisplayName,
		"style_code":    "KK524867",
		"po_number":     "MK6574J9",
		"target_qty":    req.CandidateConfig.Lines[0].TargetDailyCapacity,
		"configured_at": time.Now().UTC().UnixMilli(),
	}
	s.cfgMu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":          "APPLIED",
		"migration_sql":   migrationSQL,
		"compiled_rule":   rule,
		"operator_manual": manual,
	})
}

func (s *EdgeServer) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.activeConfig)
}

type FloorIssueResponse struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id"`
	IssueType  string     `json:"issue_type"`
	Severity   string     `json:"severity"`
	PlantID    string     `json:"plant_id"`
	LineID     string     `json:"line_id"`
	StationID  string     `json:"station_id,omitempty"`
	MachineID  string     `json:"machine_id,omitempty"`
	OperatorID string     `json:"operator_id,omitempty"`
	Title      string     `json:"title"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	OwnerID    string     `json:"owner_id"`
	Status     string     `json:"status"`
}

func (s *EdgeServer) handleGetIssues(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.db == nil {
		_ = json.NewEncoder(w).Encode([]FloorIssueResponse{})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to begin transaction: %v", err), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	tenantID, tErr := intakeTenant()
	if tErr != nil || tenantID == "" {
		http.Error(w, "Tenant identity unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID); err != nil {
		http.Error(w, fmt.Sprintf("Failed to set tenant context: %v", err), http.StatusInternalServerError)
		return
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT id, tenant_id, issue_type, severity, plant_id, line_id,
		       COALESCE(station_id, ''), COALESCE(machine_id, ''), COALESCE(operator_id, ''),
		       title, started_at, resolved_at, owner_id, status
		FROM floor_issues
		WHERE status IN ('open', 'in_progress')
		ORDER BY started_at DESC;
	`)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to query floor issues: %v", err), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	issues := make([]FloorIssueResponse, 0)
	for rows.Next() {
		var iss FloorIssueResponse
		var resolvedAt sql.NullTime
		if err := rows.Scan(
			&iss.ID, &iss.TenantID, &iss.IssueType, &iss.Severity, &iss.PlantID, &iss.LineID,
			&iss.StationID, &iss.MachineID, &iss.OperatorID,
			&iss.Title, &iss.StartedAt, &resolvedAt, &iss.OwnerID, &iss.Status,
		); err == nil {
			if resolvedAt.Valid {
				iss.ResolvedAt = &resolvedAt.Time
			}
			issues = append(issues, iss)
		}
	}
	_ = json.NewEncoder(w).Encode(issues)
}
func (s *EdgeServer) handleOnboardingTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="agiparel_preboarding_template.csv"`)
	_, _ = w.Write([]byte(onboarding.GenerateTemplateCSV()))
}

// handleOnboardingUpload is deliberately retired. The old CSV importer wrote directly
// into machine, worker, store and work-order tables and could assign invented values.
// Use the tenant-scoped /documents evidence pipeline and reviewed factory references.
func (s *EdgeServer) handleOnboardingUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Link", "</documents>; rel=alternate")
	http.Error(w, "Legacy direct factory import retired: upload originals at /documents and review candidates in /factory-setup. No operational records were changed.", http.StatusGone)
}

func (s *EdgeServer) handlePlantOverview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	s.cfgMu.Lock()
	cfg := s.activeConfig
	s.cfgMu.Unlock()

	type LineSummary struct {
		LineID   string  `json:"line_id"`
		Style    string  `json:"style"`
		Achieved int     `json:"achieved"`
		Target   int     `json:"target"`
		DHU      float64 `json:"dhu"`
		Status   string  `json:"status"`
	}

	var lines []LineSummary
	if s.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err == nil {
			defer tx.Rollback()
			tenantID, _ := cfg["tenant_id"].(string)
			if tenantID == "" {
				tenantID = "TENANT_DEFAULT"
			}
			_, _ = tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID)
			rows, qErr := tx.QueryContext(ctx, `
				SELECT dwo.line_id, sm.style_code, dwo.ordered_qty,
				       COALESCE((SELECT SUM(actual_units) FROM hourly_line_metrics h WHERE h.line_id = dwo.line_id AND h.shift_date = CURRENT_DATE), 0) AS achieved,
				       COALESCE((SELECT SUM(defect_units) FROM hourly_line_metrics h WHERE h.line_id = dwo.line_id AND h.shift_date = CURRENT_DATE), 0) AS defects,
				       (SELECT COUNT(*) FROM floor_issues fi WHERE fi.line_id = dwo.line_id AND fi.status IN ('open', 'in_progress')) AS open_issues
				FROM dynamic_work_orders dwo
				JOIN styles_master sm ON dwo.style_id = sm.id
				WHERE dwo.status IN ('IN_PROGRESS', 'PLANNED')
				ORDER BY dwo.line_id;
			`)
			if qErr == nil {
				for rows.Next() {
					var ls LineSummary
					var defects, openIssues int
					if err := rows.Scan(&ls.LineID, &ls.Style, &ls.Target, &ls.Achieved, &defects, &openIssues); err == nil {
						if ls.Achieved > 0 {
							ls.DHU = float64(defects) / float64(ls.Achieved) * 100.0
						}
						ls.Status = "ok"
						if openIssues > 0 || ls.DHU > 2.5 {
							ls.Status = "warn"
						}
						lines = append(lines, ls)
					}
				}
				rows.Close()
			}
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"config": cfg,
		"lines":  lines,
	})
}

func (s *EdgeServer) loadCumulativeWorkbook() *onboarding.FactoryWorkbook {
	wb := &onboarding.FactoryWorkbook{TenantID: "TENANT_DEFAULT", ShiftStartHour: 8, BundleSize: 20}
	if data, err := os.ReadFile("./data/staging/output/factory_workbook.json"); err == nil {
		if err = json.Unmarshal(data, wb); err != nil {
			log.Printf("[ERROR] Malformed cumulative workbook: %v", err)
		}
	}
	return wb
}

// Upload raw documents, then run the same deterministic+AI intake executable as the CLI.
// Serialized re-ingestion prevents two managers from corrupting the manifest simultaneously.
func (s *EdgeServer) handlePlanningUploadDocs(w http.ResponseWriter, r *http.Request) {
	s.handlePlanningUploadJob(w, r)
}

// intakeFailureSummary avoids echoing credentials or full model replies to browsers.
func intakeFailureSummary(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.Contains(line, "[FATAL]") || strings.Contains(line, "[ERROR]") {
			// pgx errors may include a connection URL: do not expose the full diagnostics.
			if strings.Contains(strings.ToLower(line), "postgres") || strings.Contains(strings.ToLower(line), "database") {
				return "PostgreSQL import failed; inspect container logs for the exact constraint."
			}
			if strings.Contains(line, "documents failed extraction") {
				continue // Prefer the per-file error above the aggregate failure.
			}
			if n := strings.Index(line, "[ERROR]"); n >= 0 {
				line = line[n+len("[ERROR]"):]
			} else if n := strings.Index(line, "[FATAL]"); n >= 0 {
				line = line[n+len("[FATAL]"):]
			}
			if len(line) > 320 {
				line = line[:320] + "..."
			}
			return strings.TrimSpace(line)
		}
	}
	return "See container logs for the specific extraction error."
}

// Legacy cumulative-workbook planning is not authoritative. The new material
// scenario workflow uses staged buyer evidence and explicit hold states.
func (s *EdgeServer) handlePlanningAssessment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Link", "</material-planning>; rel=alternate")
	http.Error(w, "Legacy workbook assessment is retired. Use /order-intake and /material-planning for proposed, source-backed planning.", http.StatusGone)
}

func (s *EdgeServer) handlePlanningQuickFix(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// A proposed worker substitution or new fabric receipt is not evidence that it happened.
	// In particular never invent rolls, mark absent workers present, or repair machines by changing a flag.
	http.Error(w, "Cannot automatically change physical inventory, attendance or machine status. Upload a verified update, then reassess.", http.StatusConflict)
}

// Do not permit a legacy workbook or PIN to release an unverified plan.
// A separate approved, source-backed planning release will be implemented
// after factory and order-domain validation; the v6 proposed HOLD is unchanged.
func (s *EdgeServer) handlePlanningApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "Legacy plan locking is disabled: no verified factory capacity or material authority is established by uploaded documents.", http.StatusConflict)
}

func (s *EdgeServer) handlePlanningEmail(w http.ResponseWriter, r *http.Request) {
	// Never claim SENT before a real SMTP provider accepted the plan packet.
	http.Error(w, "Email dispatch is not configured; print the locked plan instead", http.StatusNotImplemented)
}

func (s *EdgeServer) handleCuttingOptimizeGeometry(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(os.Getenv("ENV"), "production") || strings.EqualFold(os.Getenv("AGIPAREL_ENV"), "production") {
		http.Error(w, "Synthetic 2D geometry optimizer is disabled in production", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		OrderID        string               `json:"order_id"`
		StyleCode      string               `json:"style_code"`
		RollLengthM    float64              `json:"roll_length_m"`
		UsableWidthCm  float64              `json:"usable_width_cm"`
		GarmentsPerPly int                  `json:"garments_per_ply"`
		Defects        []cutting.DefectSpot `json:"defects"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	plan := cutting.Optimize2DMarkerAndVision(
		req.OrderID, req.StyleCode, req.RollLengthM, req.UsableWidthCm, req.GarmentsPerPly, req.Defects,
	)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(plan)
}

// Author: Sunil Jain, CyberinQ LLC
func (s *EdgeServer) handleResolveIssue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.db == nil {
		http.Error(w, "Database not configured", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		IssueID string `json:"issue_id"`
		Action  string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || strings.TrimSpace(req.IssueID) == "" {
		http.Error(w, "Invalid issue resolution payload", http.StatusBadRequest)
		return
	}
	tenantID, tErr := intakeTenant()
	if tErr != nil || tenantID == "" {
		http.Error(w, "Tenant identity unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE floor_issues
		SET status = 'resolved', resolved_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND tenant_id = $2 AND status IN ('open', 'in_progress');
	`, req.IssueID, tenantID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		http.Error(w, "Issue not found or already resolved", http.StatusNotFound)
		return
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "RESOLVED", "issue_id": req.IssueID})
}
