// Package avionics implements Roadmap Phase 12 (AERO-1201): Integrated Modular
// Avionics (IMA) ARINC 653 time-and-space partitioning schedulability verification
// and XML configuration export, plus ARINC 664 (AFDX) Virtual Link Network Calculus
// worst-case end-to-end latency analysis.
package avionics

import (
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"sort"
)

// ARINC653Partition defines a time-and-space isolated IMA compute partition.
type ARINC653Partition struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	DAL           string  `json:"dal"` // A..E
	MemoryKB      int     `json:"memory_kb"`
	WindowOffsetMs float64 `json:"window_offset_ms"`
	WindowDurMs   float64 `json:"window_duration_ms"`
}

// ARINC653Module defines one IMA compute module's major frame schedule.
type ARINC653Module struct {
	ModuleName     string              `json:"module_name"`
	MajorFrameMs   float64             `json:"major_frame_ms"`
	TotalMemoryKB  int                 `json:"total_memory_kb"`
	Partitions     []ARINC653Partition `json:"partitions"`
}

// ARINC653Report summarizes temporal & spatial partitioning verification.
type ARINC653Report struct {
	Valid              bool     `json:"valid"`
	CPUUtilizationPct  float64  `json:"cpu_utilization_pct"`
	MemoryUsedKB       int      `json:"memory_used_kb"`
	OverlapCount       int      `json:"overlap_count"`
	Violations         []string `json:"violations,omitempty"`
}

// ValidateARINC653Schedule verifies zero window overlaps, frame containment,
// and strict memory isolation bounds.
func ValidateARINC653Schedule(mod ARINC653Module) (ARINC653Report, error) {
	if mod.MajorFrameMs <= 0 || mod.TotalMemoryKB <= 0 {
		return ARINC653Report{}, errors.New("avionics: major_frame_ms and total_memory_kb must be positive")
	}
	parts := append([]ARINC653Partition(nil), mod.Partitions...)
	sort.Slice(parts, func(i, j int) bool {
		if parts[i].WindowOffsetMs != parts[j].WindowOffsetMs {
			return parts[i].WindowOffsetMs < parts[j].WindowOffsetMs
		}
		return parts[i].ID < parts[j].ID
	})

	var viols []string
	overlaps := 0
	usedMs := 0.0
	usedMem := 0

	for i, p := range parts {
		usedMem += p.MemoryKB
		if p.WindowOffsetMs < 0 || p.WindowDurMs <= 0 {
			viols = append(viols, fmt.Sprintf("partition %q has invalid window [%.3f, +%.3f ms]", p.ID, p.WindowOffsetMs, p.WindowDurMs))
			continue
		}
		end := p.WindowOffsetMs + p.WindowDurMs
		if end > mod.MajorFrameMs+1e-9 {
			viols = append(viols, fmt.Sprintf("partition %q window end %.3f ms exceeds major frame %.3f ms", p.ID, end, mod.MajorFrameMs))
		}
		usedMs += p.WindowDurMs
		if i > 0 {
			prevEnd := parts[i-1].WindowOffsetMs + parts[i-1].WindowDurMs
			if p.WindowOffsetMs < prevEnd-1e-9 {
				overlaps++
				viols = append(viols, fmt.Sprintf("temporal overlap between %q (ends %.3f ms) and %q (starts %.3f ms)", parts[i-1].ID, prevEnd, p.ID, p.WindowOffsetMs))
			}
		}
	}
	if usedMem > mod.TotalMemoryKB {
		viols = append(viols, fmt.Sprintf("spatial memory oversubscribed: %d KB > %d KB", usedMem, mod.TotalMemoryKB))
	}

	return ARINC653Report{
		Valid:             len(viols) == 0,
		CPUUtilizationPct: (usedMs / mod.MajorFrameMs) * 100.0,
		MemoryUsedKB:      usedMem,
		OverlapCount:      overlaps,
		Violations:        viols,
	}, nil
}

type arinc653XML struct {
	XMLName      xml.Name            `xml:"ARINC_653_Module"`
	ModuleName   string              `xml:"ModuleName,attr"`
	MajorFrameMs float64             `xml:"MajorFrameMs,attr"`
	Windows      []arinc653WindowXML `xml:"Module_Schedule>Partition_Schedule>Window_Schedule"`
}

type arinc653WindowXML struct {
	PartitionName string  `xml:"PartitionNameRef,attr"`
	OffsetMs      float64 `xml:"WindowStartMs,attr"`
	DurationMs    float64 `xml:"WindowDurationMs,attr"`
}

// ExportARINC653XML serializes a validated IMA module schedule into ARINC 653 XML.
func ExportARINC653XML(mod ARINC653Module) ([]byte, error) {
	rep, err := ValidateARINC653Schedule(mod)
	if err != nil {
		return nil, err
	}
	if !rep.Valid {
		return nil, fmt.Errorf("avionics: refusing to export invalid ARINC 653 schedule: %v", rep.Violations)
	}
	doc := arinc653XML{
		ModuleName:   mod.ModuleName,
		MajorFrameMs: mod.MajorFrameMs,
		Windows:      make([]arinc653WindowXML, 0, len(mod.Partitions)),
	}
	for _, p := range mod.Partitions {
		doc.Windows = append(doc.Windows, arinc653WindowXML{
			PartitionName: p.Name,
			OffsetMs:      p.WindowOffsetMs,
			DurationMs:    p.WindowDurMs,
		})
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(raw, '\n')...), nil
}

// AFDXVirtualLink configures one ARINC 664 Part 7 deterministic Virtual Link.
type AFDXVirtualLink struct {
	VLID          uint16  `json:"vl_id"`
	Name          string  `json:"name"`
	BAGMs         float64 `json:"bag_ms"`        // Bandwidth Allocation Gap (1,2,4,8,16,32,64,128 ms)
	LMaxBytes     int     `json:"lmax_bytes"`    // Max Ethernet frame size (64..1518 bytes)
	Hops          int     `json:"hops"`          // Number of AFDX switches traversed (>=1)
	MaxAllowedMs  float64 `json:"max_allowed_ms"`
}

// AFDXLinkResult reports Network Calculus bounded latency for one Virtual Link.
type AFDXLinkResult struct {
	VLID               uint16  `json:"vl_id"`
	Name               string  `json:"name"`
	RateMbps           float64 `json:"rate_mbps"`
	WorstCaseLatencyMs float64 `json:"worst_case_latency_ms"`
	WithinBudget       bool    `json:"within_budget"`
}

// AFDXNetworkReport summarizes aggregate AFDX switch utilization and latency bounds.
type AFDXNetworkReport struct {
	LinkRateMbps       float64          `json:"link_rate_mbps"`
	AggregateLoadMbps  float64          `json:"aggregate_load_mbps"`
	UtilizationPct     float64          `json:"utilization_pct"`
	MaxEndToEndMs      float64          `json:"max_end_to_end_ms"`
	Pass               bool             `json:"pass"`
	Links              []AFDXLinkResult `json:"links"`
}

// EvaluateAFDXLatency computes deterministic Network Calculus worst-case
// end-to-end latency bounds across a switched ARINC 664 AFDX avionics network.
func EvaluateAFDXLatency(linkRateMbps float64, switchTechLatencyMs float64, vls []AFDXVirtualLink) (AFDXNetworkReport, error) {
	if linkRateMbps <= 0 {
		linkRateMbps = 100.0 // Standard 100BASE-TX AFDX
	}
	if switchTechLatencyMs <= 0 {
		switchTechLatencyMs = 0.016 // 16 us typical AFDX switch fabric delay
	}
	if len(vls) == 0 {
		return AFDXNetworkReport{}, errors.New("avionics: at least 1 AFDX virtual link required")
	}

	linkBitsPerMs := linkRateMbps * 1000.0 // Mbps * 1e6 / 1e3 = bits/ms
	totalBurstBits := 0.0
	aggRateMbps := 0.0

	for _, vl := range vls {
		if vl.BAGMs < 1 || vl.BAGMs > 128 || vl.LMaxBytes < 64 || vl.LMaxBytes > 1518 {
			return AFDXNetworkReport{}, fmt.Errorf("avionics: VL %d out of ARINC 664 bounds (BAG=%.1f LMax=%d)", vl.VLID, vl.BAGMs, vl.LMaxBytes)
		}
		frameBits := float64(vl.LMaxBytes+20) * 8.0 // Include 20B Ethernet preamble + IFG
		totalBurstBits += frameBits
		aggRateMbps += (frameBits / vl.BAGMs) / 1000.0
	}

	utilPct := (aggRateMbps / linkRateMbps) * 100.0
	allPass := aggRateMbps < linkRateMbps
	maxE2E := 0.0
	results := make([]AFDXLinkResult, 0, len(vls))

	// Network Calculus per-hop worst-case FIFO switch backlog bound:
	// D_hop = (sum_j b_j) / R + tech_delay
	perHopQueueMs := totalBurstBits / linkBitsPerMs
	for _, vl := range vls {
		hops := vl.Hops
		if hops < 1 {
			hops = 1
		}
		frameBits := float64(vl.LMaxBytes+20) * 8.0
		vlRateMbps := (frameBits / vl.BAGMs) / 1000.0
		// End-system transmission serialization + per-hop switch fabric & worst-case FIFO queueing.
		txMs := frameBits / linkBitsPerMs
		wcMs := txMs + float64(hops)*(perHopQueueMs+switchTechLatencyMs)
		if math.IsInf(wcMs, 0) || math.IsNaN(wcMs) {
			wcMs = 999.0
		}
		ok := aggRateMbps < linkRateMbps && (vl.MaxAllowedMs <= 0 || wcMs <= vl.MaxAllowedMs)
		if !ok {
			allPass = false
		}
		if wcMs > maxE2E {
			maxE2E = wcMs
		}
		results = append(results, AFDXLinkResult{
			VLID:               vl.VLID,
			Name:               vl.Name,
			RateMbps:           vlRateMbps,
			WorstCaseLatencyMs: wcMs,
			WithinBudget:       ok,
		})
	}

	return AFDXNetworkReport{
		LinkRateMbps:      linkRateMbps,
		AggregateLoadMbps: aggRateMbps,
		UtilizationPct:    utilPct,
		MaxEndToEndMs:     maxE2E,
		Pass:              allPass,
		Links:             results,
	}, nil
}
