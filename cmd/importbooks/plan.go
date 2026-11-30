package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"9itchi-job-api/core"
	"9itchi-job-api/core/logos"
	"9itchi-job-api/models/api"
)

const (
	// bom starts the CSV files so that Excel reads their accents as UTF-8.
	bom         = "\xef\xbb\xbf"
	planFile    = "import-plan.csv"
	resultsFile = "import-results.csv"
	// skipFile lists, one file name per line, the PDFs already on the site: plan marks them « non ».
	skipFile = "deja-sur-le-site.txt"
	// logoDir holds the logos found by plan; overrideDir holds logos the admin drops in by hand (same name as the PDF).
	logoDir     = "logos-detectes"
	overrideDir = "logos"
	// maxPages matches the server (services.maxBookPages): a longer PDF is refused there.
	maxPages = 500
)

// planRow is one line of import-plan.csv.
type planRow struct {
	File       string // file name inside the folder
	Import     bool   // « importer » oui | non
	Company    string // sent as the company of the book; empty = the AI reads it from the PDF
	Pages      int
	HasText    bool
	Domain     string // the company's website found in the PDF
	Logo       string // logo file, relative to the folder; empty = none
	LogoSource string
	Note       string
}

var planHeader = []string{"fichier", "importer", "entreprise", "pages", "texte", "site", "logo", "source du logo", "remarque"}

// titleNoise is what book file names add around the company name.
var titleNoise = regexp.MustCompile(`(?i)\b(pfe[\s_-]*book|book[\s_-]*pfe|catalogue[\s_-]*pfe|stages?|pfe|book|20\d\d(\s*[-–]\s*20\d\d)?|v\d+(\.\d+)?)\b`)

// companyFromFile turns « PFE Book - 2027 - Rose Blanche Group.pdf » into « Rose Blanche Group ».
func companyFromFile(name string) string {
	s := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	s = strings.NewReplacer("_", " ").Replace(s)
	cleaned := titleNoise.ReplaceAllString(s, " ")
	cleaned = strings.Trim(strings.Join(strings.Fields(cleaned), " "), " -–&|.,")
	cleaned = strings.Join(strings.Fields(strings.ReplaceAll(cleaned, " - ", " ")), " ")
	if cleaned == "" {
		return strings.TrimSpace(s)
	}
	return cleaned
}

// runPlan reads the folder and writes import-plan.csv and the logos it found.
func runPlan(dir string, web bool, out io.Writer) error {
	files, err := pdfFiles(dir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("aucun PDF dans %s", dir)
	}
	if err := os.MkdirAll(filepath.Join(dir, logoDir), 0o755); err != nil {
		return err
	}
	skip, err := readSkipList(filepath.Join(dir, skipFile))
	if err != nil {
		return err
	}
	finder := newLogoFinder(web)
	rows := make([]planRow, 0, len(files))
	for i, f := range files {
		var row planRow
		if skip[strings.ToLower(f)] {
			// Already on the site: not read again, no logo searched.
			row = planRow{File: f, Company: companyFromFile(f), Note: "déjà sur le site"}
		} else {
			row = planFile1(dir, f, finder)
		}
		rows = append(rows, row)
		logo := "pas de logo"
		if row.Logo != "" {
			logo = "logo : " + row.LogoSource
		}
		status := "à importer"
		if !row.Import {
			status = "ignoré (" + row.Note + ")"
		}
		fmt.Fprintf(out, "[%d/%d] %s → %s · %s · %s\n", i+1, len(files), f, row.Company, logo, status)
	}
	if err := writePlan(filepath.Join(dir, planFile), rows); err != nil {
		return err
	}
	n := 0
	for _, r := range rows {
		if r.Import {
			n++
		}
	}
	fmt.Fprintf(out, "\n%s écrit : %d PDF à importer sur %d. Vérifiez-le, puis lancez « importbooks run ».\n", planFile, n, len(rows))
	return nil
}

func planFile1(dir, name string, finder *logoFinder) planRow {
	row := planRow{File: name, Import: true, Company: companyFromFile(name)}
	path := filepath.Join(dir, name)
	info, err := os.Stat(path)
	if err != nil {
		row.Import, row.Note = false, "illisible"
		return row
	}
	if info.Size() > api.MaxBookPDF {
		row.Import, row.Note = false, "plus de 20 Mo : à compresser"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		row.Import, row.Note = false, "illisible"
		return row
	}
	pages, err := core.PDFPages(data, maxPages)
	switch {
	case err == core.ErrTooManyPages:
		row.Import, row.Note = false, fmt.Sprintf("plus de %d pages", maxPages)
	case err != nil:
		row.Import, row.Note = false, "PDF illisible"
	default:
		row.Pages = len(pages)
		row.HasText = hasText(pages)
		if !row.HasText {
			row.Import, row.Note = false, "PDF sans texte (pages en images) : à passer à l'OCR"
		}
	}
	text := strings.Join(pages, "\n")
	row.Domain = logos.CompanyDomain(text, row.Company)
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	if p := overrideLogo(dir, stem); p != "" {
		row.Logo, row.LogoSource = p, "fichier déposé dans logos/"
		return row
	}
	if row.Domain == "" {
		// Nothing in the PDF: try the obvious names (acme.tn, acme.com.tn, acme.com), kept only when the home page
		// names the company.
		if d := finder.guessDomain(row.Company); d != "" {
			row.Domain = d
			row.Note = strings.TrimPrefix(row.Note+" ; site deviné d'après le nom", " ; ")
		}
	}
	if img, source := finder.find(row.Domain); img != nil {
		rel := filepath.Join(logoDir, stem+".png")
		if err := os.WriteFile(filepath.Join(dir, rel), img, 0o644); err == nil {
			row.Logo, row.LogoSource = rel, source
		}
	}
	return row
}

func hasText(pages []string) bool {
	n := 0
	for _, p := range pages {
		n += len(strings.Join(strings.Fields(p), ""))
	}
	// The server only refuses a PDF with no text at all; a few stray characters cannot be read into topics either.
	return n >= 200
}

// overrideLogo finds logos/<stem>.png|jpg|jpeg|webp, the logo the admin chose by hand.
func overrideLogo(dir, stem string) string {
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp"} {
		rel := filepath.Join(overrideDir, stem+ext)
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			return rel
		}
	}
	return ""
}

func pdfFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			out = append(out, e.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

// The CSV is written for Excel in French: UTF-8 with a BOM, « ; » between fields.
func writePlan(path string, rows []planRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(bom); err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Comma = ';'
	_ = w.Write(planHeader)
	for _, r := range rows {
		_ = w.Write([]string{r.File, yesNo(r.Import), r.Company, strconv.Itoa(r.Pages), yesNo(r.HasText), r.Domain, r.Logo, r.LogoSource, r.Note})
	}
	w.Flush()
	return w.Error()
}

func readPlan(path string) ([]planRow, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s introuvable : lancez d'abord « importbooks plan » (%w)", filepath.Base(path), err)
	}
	text := strings.TrimPrefix(string(data), bom)
	r := csv.NewReader(strings.NewReader(text))
	// Excel may save with « , » or « ; »: take the one of the header line.
	if first, _, _ := strings.Cut(text, "\n"); strings.Count(first, ";") < strings.Count(first, ",") {
		r.Comma = ','
	} else {
		r.Comma = ';'
	}
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s : %w", filepath.Base(path), err)
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("%s est vide", filepath.Base(path))
	}
	col := map[string]int{}
	for i, h := range recs[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	if _, ok := col["fichier"]; !ok {
		return nil, fmt.Errorf("%s : colonne « fichier » absente", filepath.Base(path))
	}
	var rows []planRow
	for _, rec := range recs[1:] {
		file := get(rec, "fichier")
		if file == "" {
			continue
		}
		pages, _ := strconv.Atoi(get(rec, "pages"))
		rows = append(rows, planRow{File: file, Import: isYes(get(rec, "importer")), Company: get(rec, "entreprise"), Pages: pages,
			HasText: isYes(get(rec, "texte")), Domain: get(rec, "site"), Logo: get(rec, "logo"), LogoSource: get(rec, "source du logo"),
			Note: get(rec, "remarque")})
	}
	return rows, nil
}

func yesNo(b bool) string {
	if b {
		return "oui"
	}
	return "non"
}

func isYes(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "oui", "o", "yes", "y", "1", "x", "true":
		return true
	}
	return false
}

// readSkipList reads skipFile: one PDF file name per line, « # » starts a comment. A missing file is an empty list.
func readSkipList(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), bom), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.EqualFold(filepath.Ext(line), ".pdf") {
			line += ".pdf"
		}
		out[strings.ToLower(line)] = true
	}
	return out, nil
}
