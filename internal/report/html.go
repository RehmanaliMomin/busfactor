package report

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"math"
	"strings"
)

// WriteJSON writes the machine-readable report.
func WriteJSON(w io.Writer, r *Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"pct":       func(f float64) int { return int(math.Round(f * 100)) },
	"level":     Level,
	"join":      func(s []string) string { return strings.Join(s, ", ") },
	"thousands": func(n int) string { return thousands(n) },
	"plural":    plural,
	"ago":       func(r *Report, p PersonRow) string { return ago(r.AsOf, p.LastCommit) },
	"serious":   SeriousSummary,
	"summary":   func(rk Risk) string { return stripANSI(riskSummary(palette{}, rk)) },
	"card":      func(r *Report) template.HTML { return template.HTML(SVG(r)) }, // #nosec G203 -- SVG() escapes all text
	"date":      func(r *Report) string { return r.LatestCommit.Format("2006-01-02") },
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>busfactor · {{.Repo}}</title>
<style>
:root{--bg:#f8fafc;--fg:#0f172a;--mut:#64748b;--card:#fff;--line:#e2e8f0;--bus:#f5b301;--crit:#dc2626;--warn:#d97706;--ok:#16a34a}
@media (prefers-color-scheme:dark){:root{--bg:#0b1020;--fg:#e2e8f0;--mut:#94a3b8;--card:#141a33;--line:#262e52}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}
main{max-width:1100px;margin:0 auto;padding:32px 20px 64px}
h1{font-size:28px;margin:0 0 4px}h2{font-size:15px;letter-spacing:.08em;text-transform:uppercase;color:var(--mut);margin:36px 0 12px}
.badge{display:inline-block;background:var(--bus);color:#111;font-weight:700;border-radius:6px;padding:2px 10px;margin-right:8px}
.mut{color:var(--mut)}.card svg{width:100%;height:auto;border-radius:16px;display:block}
table{width:100%;border-collapse:collapse;background:var(--card);border:1px solid var(--line);border-radius:12px;overflow:hidden}
th,td{text-align:left;padding:8px 12px;border-bottom:1px solid var(--line);vertical-align:top}th{font-size:12px;text-transform:uppercase;letter-spacing:.06em;color:var(--mut)}
th[data-k]{cursor:pointer}td.n,th.n{text-align:right;font-variant-numeric:tabular-nums}
.bf{font-weight:700;border-radius:6px;padding:1px 8px;color:#fff}.critical{background:var(--crit)}.warning{background:var(--warn)}.ok,.healthy{background:var(--ok)}
.risk{background:var(--card);border:1px solid var(--line);border-left:5px solid var(--crit);border-radius:10px;padding:10px 14px;margin:8px 0}
.risk.concentrated,.risk.codeowners-shadow,.risk.codeowners-rubber-stamp{border-left-color:var(--warn)}
.roast{font-style:italic;color:var(--mut);margin-top:2px}.head{font-size:20px;font-weight:600;margin:16px 0}
footer{margin-top:48px;color:var(--mut);font-size:13px}code{font-size:13px}
</style>
</head>
<body><main>
<h1><span class="badge">busfactor</span>{{.Repo}}</h1>
<div class="mut">@ {{.Head}} · last commit {{date .}} · {{plural .Stats.Commits "commit" "commits"}} · {{plural .Stats.Files "file" "files"}} · {{plural .Stats.People "person" "people"}} ({{.Stats.Departed}} departed)</div>
<div class="head">{{if .Serious}}{{serious .}}{{else}}{{.Headline}}{{end}}</div>
{{if and .Spotlight (not .Serious)}}<p class="roast">{{.Spotlight}}</p>{{end}}
<div class="card">{{card .}}</div>
{{range .Warnings}}<p class="mut">warning: {{.}}</p>{{end}}

<h2>Top risks</h2>
{{if not .Risks}}<p>No critical risks found.</p>{{end}}
{{range .Risks}}<div class="risk {{.Kind}}"><div>{{summary .}}</div>{{if and .Roast (not $.Serious)}}<div class="roast">{{.Roast}}</div>{{end}}</div>{{end}}

{{if .Gates}}<h2>CI gate</h2>
<table><tr><th>Pattern</th><th class="n">Files</th><th class="n">Bus factor</th><th class="n">Min</th><th>Result</th><th>Key people</th></tr>
{{range .Gates}}<tr><td><code>{{.Pattern}}</code></td><td class="n">{{.Files}}</td><td class="n">{{.BusFactor}}</td><td class="n">{{.Min}}</td><td>{{if .Pass}}PASS{{else}}<b>FAIL</b>{{end}}</td><td>{{join .KeyPeople}}</td></tr>{{end}}
</table>{{end}}

<h2>Directories</h2>
<table class="sortable"><thead><tr><th data-k="s">Directory</th><th class="n" data-k="n">Files</th><th class="n" data-k="n">Bus factor</th><th data-k="s">Top owner</th><th class="n" data-k="n">Share</th><th data-k="s">Key people</th></tr></thead><tbody>
{{range .Directories}}<tr><td><code>{{.Path}}</code></td><td class="n">{{.Files}}</td><td class="n"><span class="bf {{level .BusFactor}}">{{.BusFactor}}</span></td><td>{{.TopOwner}}{{if .TopOwnerDeparted}} <span class="mut">(departed)</span>{{end}}</td><td class="n">{{pct .TopShare}}%</td><td>{{if and (eq .BusFactor 0) .DepartedOwners}}<span class="mut">archaeological site: {{join .DepartedOwners}}</span>{{else}}{{join .KeyPeople}}{{end}}</td></tr>
{{end}}</tbody></table>

<h2>People</h2>
<table class="sortable"><thead><tr><th data-k="s">Name</th><th class="n" data-k="n">Files authored</th><th class="n" data-k="n">Share</th><th class="n" data-k="n">Commits</th><th data-k="s">Last commit</th><th data-k="s">Sole key person for</th></tr></thead><tbody>
{{range .People}}<tr><td>{{.Name}}</td><td class="n">{{.FilesAuthored}}</td><td class="n">{{pct .Share}}%</td><td class="n">{{.Commits}}</td><td>{{ago $ .}}{{if .Departed}} <b>(departed)</b>{{end}}</td><td>{{join .SoleKeyFor}}</td></tr>
{{end}}</tbody></table>

{{with .CodeOwners}}<h2>CODEOWNERS <span class="mut">({{.Path}}, {{.Rules}} rules)</span></h2>
<table><tr><th>Owner</th><th>Status</th><th>Patterns</th><th class="n">Files</th><th class="n">Authored</th><th>Matched</th></tr>
{{range .Findings}}<tr><td><code>{{.Owner}}</code></td><td>{{.Kind}}</td><td><code>{{join .Patterns}}</code></td><td class="n">{{.Files}}</td><td class="n">{{.Authored}}</td><td>{{.Name}}</td></tr>{{end}}
{{range .Shadows}}<tr><td>{{.Name}}</td><td>not listed</td><td><code>{{.Dir}}</code></td><td></td><td class="n">{{pct .Share}}%</td><td></td></tr>{{end}}
</table>{{end}}

<footer>Generated by <a href="https://github.com/RehmanaliMomin/busfactor">busfactor</a> {{.Version}} · Degree-of-Authorship + truck factor (Avelino et al., ICPC 2016) · departed = no commits in {{.Settings.DepartedMonths}} months · recency half-life {{.Settings.HalfLifeDays}} days · computed locally from git history.</footer>
</main>
<script>
document.querySelectorAll("table.sortable th[data-k]").forEach(function(th,i){th.addEventListener("click",function(){var tb=th.closest("table").tBodies[0],rows=[].slice.call(tb.rows),num=th.dataset.k==="n",dir=th.dataset.dir==="a"?-1:1;th.dataset.dir=dir===1?"a":"d";rows.sort(function(a,b){var x=a.cells[i].innerText,y=b.cells[i].innerText;if(num){return dir*((parseFloat(y)||0)-(parseFloat(x)||0))}return dir*x.localeCompare(y)});rows.forEach(function(r){tb.appendChild(r)})})});
</script>
</body></html>
`))

// WriteHTML renders a single-file HTML report (no external assets).
func WriteHTML(w io.Writer, r *Report) error {
	if err := htmlTmpl.Execute(w, r); err != nil {
		return fmt.Errorf("html: %w", err)
	}
	return nil
}
