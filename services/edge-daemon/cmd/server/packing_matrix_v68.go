// Author: Sunil Jain, CyberinQ LLC
// Export Packing Matrix & CBM Calculator: Solid, Ratio, and Mixed cartonization
// with strict PO-quantity conservation, Net/Gross weight, and CBM totals.
package main

import (
	"fmt"
	"math"
	"net/http"
	"strings"
)

type packingMatrixLineV68 struct {
	Color         string         `json:"color"`
	SizeBreakdown map[string]int `json:"size_breakdown"` // e.g. {"S":200,"M":400,"L":400}
	Assortment    string         `json:"assortment"`     // SOLID | RATIO | MIXED
	PcsPerCarton  int            `json:"pcs_per_carton"`
	RatioPerBox   map[string]int `json:"ratio_per_box,omitempty"`
	LengthCM      float64        `json:"length_cm"`
	WidthCM       float64        `json:"width_cm"`
	HeightCM      float64        `json:"height_cm"`
	GarmentNetKG  float64        `json:"garment_net_kg"`
	CartonTareKG  float64        `json:"carton_tare_kg"`
}

type packingMatrixRequestV68 struct {
	PONumber   string                 `json:"po_number"`
	StyleCode  string                 `json:"style_code"`
	OrderedQty int                    `json:"ordered_qty"`
	Lines      []packingMatrixLineV68 `json:"lines"`
}

type packingCartonRowV68 struct {
	CartonFrom    int            `json:"carton_from"`
	CartonTo      int            `json:"carton_to"`
	CartonCount   int            `json:"carton_count"`
	Color         string         `json:"color"`
	Assortment    string         `json:"assortment"`
	SizePerCarton map[string]int `json:"size_per_carton"`
	PcsPerCarton  int            `json:"pcs_per_carton"`
	TotalPcs      int            `json:"total_pcs"`
	NetWeightKG   float64        `json:"net_weight_kg"`
	GrossWeightKG float64        `json:"gross_weight_kg"`
	CBM           float64        `json:"cbm"`
}

type packingMatrixResultV68 struct {
	PONumber          string                `json:"po_number"`
	StyleCode         string                `json:"style_code"`
	OrderedQty        int                   `json:"ordered_qty"`
	PackedQty         int                   `json:"packed_qty"`
	ConservationMatch bool                  `json:"conservation_match"`
	TotalCartons      int                   `json:"total_cartons"`
	TotalNetKG        float64               `json:"total_net_kg"`
	TotalGrossKG      float64               `json:"total_gross_kg"`
	TotalCBM          float64               `json:"total_cbm"`
	Rows              []packingCartonRowV68 `json:"rows"`
}

func calculatePackingMatrixV68(req packingMatrixRequestV68) (packingMatrixResultV68, error) {
	if len(req.Lines) == 0 {
		return packingMatrixResultV68{}, fmt.Errorf("at least one packing matrix line is required")
	}
	res := packingMatrixResultV68{
		PONumber:   strings.TrimSpace(req.PONumber),
		StyleCode:  strings.ToUpper(strings.TrimSpace(req.StyleCode)),
		OrderedQty: req.OrderedQty,
		Rows:       []packingCartonRowV68{},
	}
	cartonSeq := 1

	addRow := func(color, assort string, perBox map[string]int, pcsBox, boxes int, l, w, h, netPc, tare float64) {
		if boxes <= 0 || pcsBox <= 0 {
			return
		}
		totPcs := boxes * pcsBox
		netKG := math.Round(float64(totPcs)*netPc*1000) / 1000
		grossKG := math.Round((netKG+float64(boxes)*tare)*1000) / 1000
		cbmBox := (l * w * h) / 1000000.0
		cbm := math.Round(cbmBox*float64(boxes)*10000) / 10000

		res.Rows = append(res.Rows, packingCartonRowV68{
			CartonFrom:    cartonSeq,
			CartonTo:      cartonSeq + boxes - 1,
			CartonCount:   boxes,
			Color:         color,
			Assortment:    assort,
			SizePerCarton: perBox,
			PcsPerCarton:  pcsBox,
			TotalPcs:      totPcs,
			NetWeightKG:   netKG,
			GrossWeightKG: grossKG,
			CBM:           cbm,
		})
		cartonSeq += boxes
		res.TotalCartons += boxes
		res.PackedQty += totPcs
		res.TotalNetKG = math.Round((res.TotalNetKG+netKG)*1000) / 1000
		res.TotalGrossKG = math.Round((res.TotalGrossKG+grossKG)*1000) / 1000
		res.TotalCBM = math.Round((res.TotalCBM+cbm)*10000) / 10000
	}

	for _, ln := range req.Lines {
		if ln.PcsPerCarton <= 0 {
			return packingMatrixResultV68{}, fmt.Errorf("pcs_per_carton must be positive")
		}
		if ln.LengthCM <= 0 || ln.WidthCM <= 0 || ln.HeightCM <= 0 {
			return packingMatrixResultV68{}, fmt.Errorf("carton dimensions (length_cm, width_cm, height_cm) must be positive")
		}
		assort := strings.ToUpper(strings.TrimSpace(ln.Assortment))
		if assort == "" {
			assort = "SOLID"
		}
		color := strings.TrimSpace(ln.Color)

		switch assort {
		case "RATIO":
			ratioSum := 0
			for _, v := range ln.RatioPerBox {
				if v > 0 {
					ratioSum += v
				}
			}
			if ratioSum <= 0 {
				return packingMatrixResultV68{}, fmt.Errorf("ratio_per_box required for RATIO assortment")
			}
			fullBoxes := math.MaxInt
			for sz, r := range ln.RatioPerBox {
				if r <= 0 {
					continue
				}
				avail := ln.SizeBreakdown[sz]
				if b := avail / r; b < fullBoxes {
					fullBoxes = b
				}
			}
			if fullBoxes == math.MaxInt {
				fullBoxes = 0
			}
			if fullBoxes > 0 {
				addRow(color, "RATIO", ln.RatioPerBox, ratioSum, fullBoxes, ln.LengthCM, ln.WidthCM, ln.HeightCM, ln.GarmentNetKG, ln.CartonTareKG)
			}
			rem := map[string]int{}
			remTotal := 0
			for sz, qty := range ln.SizeBreakdown {
				left := qty - fullBoxes*ln.RatioPerBox[sz]
				if left > 0 {
					rem[sz] = left
					remTotal += left
				}
			}
			if remTotal > 0 {
				addRow(color, "MIXED_REMAINDER", rem, remTotal, 1, ln.LengthCM, ln.WidthCM, ln.HeightCM, ln.GarmentNetKG, ln.CartonTareKG)
			}

		case "MIXED":
			tot := 0
			for _, q := range ln.SizeBreakdown {
				if q > 0 {
					tot += q
				}
			}
			if tot > 0 {
				boxes := int(math.Ceil(float64(tot) / float64(ln.PcsPerCarton)))
				addRow(color, "MIXED", ln.SizeBreakdown, tot/maxInt(1, boxes), boxes, ln.LengthCM, ln.WidthCM, ln.HeightCM, ln.GarmentNetKG, ln.CartonTareKG)
			}

		default: // SOLID
			for sz, qty := range ln.SizeBreakdown {
				if qty <= 0 {
					continue
				}
				full := qty / ln.PcsPerCarton
				rem := qty % ln.PcsPerCarton
				if full > 0 {
					addRow(color, "SOLID", map[string]int{sz: ln.PcsPerCarton}, ln.PcsPerCarton, full, ln.LengthCM, ln.WidthCM, ln.HeightCM, ln.GarmentNetKG, ln.CartonTareKG)
				}
				if rem > 0 {
					addRow(color, "SOLID_REMAINDER", map[string]int{sz: rem}, rem, 1, ln.LengthCM, ln.WidthCM, ln.HeightCM, ln.GarmentNetKG, ln.CartonTareKG)
				}
			}
		}
	}

	res.ConservationMatch = req.OrderedQty <= 0 || res.PackedQty == req.OrderedQty
	return res, nil
}

func (s *EdgeServer) handlePackingMatrixCalculateV68(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req packingMatrixRequestV68
	if !candidateJSONBody(w, r, 65536, &req) {
		return
	}
	res, err := calculatePackingMatrixV68(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docJSON(w, http.StatusOK, res)
}
