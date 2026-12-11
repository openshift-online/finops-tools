package shared

import (
	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
)

// KPI is a value contract and carries exactly these fields (R-6.2).
// It is usable for cost, count, percentage and unit-cost KPIs alike (R-6.1).
type KPI struct {
	Label      string
	Value      string      // already formatted; "" means no value (R-6.2, formatting.md § 5)
	Unit       string      // optional suffix shown in the sub-line
	Sub        string      // secondary line under the value
	Comparison *Comparison // optional delta
	Polarity   Polarity    // drives the tone (R-4.5)
	Why        string      // ONE plain sentence for a finance reader (R-6.4)
}

// KPIRow is the view model for the section_kpis partial.
type KPIRow struct {
	KPIs []KPI
}

// kpiVM carries the derived tone alongside the KPI's display fields.
type kpiVM struct {
	KPI
	ToneClass string // "bad", "good", or "" — the result of Tone(direction, polarity)
	HasValue  bool   // false when Value is empty; drives the .na class
}

// ViewModel computes the tone class for each KPI.
func (r KPIRow) ViewModel() []kpiVM {
	vms := make([]kpiVM, len(r.KPIs))
	for i, k := range r.KPIs {
		vm := kpiVM{
			KPI:      k,
			HasValue: k.Value != "",
		}

		// Derive the tone class from (direction, polarity).
		// A KPI with no value takes no tone at all (modules.md § KPI row).
		if vm.HasValue && k.Comparison != nil {
			vm.ToneClass = Tone(k.Comparison.Direction(), k.Polarity)
		}

		vms[i] = vm
	}
	return vms
}

// DisplayValue returns the value to render: the KPI's formatted value if it
// has one, or the absent-value character (—) if it doesn't.
func (vm kpiVM) DisplayValue() string {
	if vm.HasValue {
		return vm.Value
	}
	return sfmt.Absent
}

// CSSClasses returns the space-separated class list for the .kpi element:
// always "kpi", plus "na" when the value is absent.
func (vm kpiVM) CSSClasses() string {
	if vm.HasValue {
		return "kpi"
	}
	return "kpi na"
}
