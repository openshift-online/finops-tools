// Package shared renders self-contained FinOps HTML reports. A report maps
// its source data to a typed [Report], then passes it to [Render]. Costs is
// the first report using this layer.
//
// A [Section] selects the KPI row, table, or figure partial and passes the
// corresponding [KPIRow], [Table], or [Figure] value. Shared sections render
// once; sections in [Panel] render for each scope. The shell scopes section
// and table IDs and derives the masthead metadata used by the CSV export.
// Supply the title, slug, month, metric, and generation time on [Report],
// not as duplicate metadata pairs.
//
// Costs represents the organizational-unit hierarchy with a Parent column.
// Its dollar-only formatters reject other currencies rather than mislabel
// amounts. The format package's Amount and AmountCompact functions retain a
// minus sign on credits and refunds without prefixing ordinary spend with +.
// KPI explanations are inline, and an empty daily series renders its data
// table without an empty chart.
package shared
