package main

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"golang.org/x/term"
)

type runOptions struct {
	JobURL, AccountURL string
	ReplaceLogos       bool
	// SameCompany imports a PDF even when the site already has a book of that company (another year, say).
	SameCompany bool
	Wait        time.Duration
	Limit       int
}

// bookAPI is what a run needs from the site; tests give a fake.
type bookAPI interface {
	listBooks() ([]api.AdminBookResponse, error)
	getBook(id string) (*api.AdminBookResponse, error)
	importBook(filename string, data []byte, company string) (*api.AdminBookResponse, error)
	listLogos() (map[string]bool, error)
	uploadLogo(company, filename string, data []byte) error
}

// resultRow is one line of import-results.csv.
type resultRow struct {
	File, BookID, Status, Company, Topics, Logo, Message string
}

func runImport(dir string, opt runOptions, out io.Writer) error {
	rows, err := readPlan(filepath.Join(dir, planFile))
	if err != nil {
		return err
	}
	email, password, err := credentials()
	if err != nil {
		return err
	}
	c := newAPIClient(opt.JobURL, opt.AccountURL)
	if err := c.login(email, password); err != nil {
		return err
	}
	fmt.Fprintf(out, "Connecté à %s\n", opt.JobURL)
	results, err := importAll(dir, rows, c, opt, out, time.Sleep)
	if werr := writeResults(filepath.Join(dir, resultsFile), results); werr != nil && err == nil {
		err = werr
	}
	return err
}

// importAll imports the planned books one at a time: the site reads each PDF with the AI in the background, and
// sending them all at once would only queue them there (and spend the AI quota in a burst).
func importAll(dir string, rows []planRow, c bookAPI, opt runOptions, out io.Writer, sleep func(time.Duration)) ([]resultRow, error) {
	existing, err := c.listBooks()
	if err != nil {
		return nil, fmt.Errorf("liste des books du site : %w", err)
	}
	site := indexBooks(existing)
	logos, err := c.listLogos()
	if err != nil {
		fmt.Fprintf(out, "attention : liste des logos illisible (%v), les logos seront envoyés quand même\n", err)
		logos = map[string]bool{}
	}
	var results []resultRow
	done := 0
	for i, row := range rows {
		if !row.Import {
			continue
		}
		if opt.Limit > 0 && done >= opt.Limit {
			break
		}
		prefix := fmt.Sprintf("[%d/%d] %s", i+1, len(rows), row.File)
		res := resultRow{File: row.File, Company: row.Company}
		if b, why, ok := site.find(row, fileSize(filepath.Join(dir, row.File))); ok && !(why == sameCompany && opt.SameCompany) {
			res.BookID, res.Status, res.Company = b.ID, b.Status, b.Company
			res.Topics = topicCount(&b)
			if why == sameCompany {
				res.Logo = "non envoyé"
				res.Message = "non importé : " + why + " déjà sur le site (" + describeBook(b) + "), relancez avec -same-company si c'est un autre book"
				fmt.Fprintf(out, "%s : non importé, %s déjà sur le site (%s)\n", prefix, why, describeBook(b))
			} else {
				res.Message = "déjà sur le site : " + why
				res.Logo = sendLogo(dir, row, b.Company, c, logos, opt.ReplaceLogos)
				fmt.Fprintf(out, "%s : déjà importé, %s (%s) · logo %s\n", prefix, why, b.Status, res.Logo)
			}
			results = append(results, res)
			continue
		}
		done++
		data, err := os.ReadFile(filepath.Join(dir, row.File))
		if err != nil {
			res.Status, res.Message = "erreur", "fichier illisible"
			fmt.Fprintf(out, "%s : fichier illisible\n", prefix)
			results = append(results, res)
			continue
		}
		b, err := c.importBook(row.File, data, row.Company)
		if err != nil {
			res.Status, res.Message = "refusé", errText(err)
			fmt.Fprintf(out, "%s : refusé (%s)\n", prefix, res.Message)
			results = append(results, res)
			if errors.Is(err, errUnauthorized) {
				return results, errors.New("session refusée par le site : arrêt")
			}
			continue
		}
		fmt.Fprintf(out, "%s : envoyé, lecture des sujets…", prefix)
		b = waitRead(c, b, opt.Wait, sleep)
		site.add(*b)
		res.BookID, res.Status, res.Company, res.Topics = b.ID, b.Status, b.Company, topicCount(b)
		if b.ImportError != "" {
			res.Message = b.ImportError
		}
		fmt.Fprintf(out, " %s · %s · %s sujets", b.Status, b.Company, res.Topics)
		// The logo goes under the company name the book ended with: its topics carry that name.
		if b.Company != "" {
			res.Logo = sendLogo(dir, row, b.Company, c, logos, opt.ReplaceLogos)
			fmt.Fprintf(out, " · logo %s", res.Logo)
		}
		fmt.Fprintln(out)
		results = append(results, res)
	}
	fmt.Fprintf(out, "\n%s écrit. Les books importés sont en brouillon : relisez-les dans l'admin (Books) avant de les publier.\n", resultsFile)
	return results, nil
}

// waitRead polls the book until its reading ends (draft or failed) or the wait is over.
func waitRead(c bookAPI, b *api.AdminBookResponse, wait time.Duration, sleep func(time.Duration)) *api.AdminBookResponse {
	step := 5 * time.Second
	for waited := time.Duration(0); b.Status == "importing" && waited < wait; waited += step {
		sleep(step)
		if nb, err := c.getBook(b.ID); err == nil {
			b = nb
		}
	}
	return b
}

func sendLogo(dir string, row planRow, company string, c bookAPI, have map[string]bool, replace bool) string {
	if row.Logo == "" {
		return "aucun"
	}
	key := services.CompanyKey(company)
	if have[key] && !replace {
		return "déjà présent"
	}
	data, err := os.ReadFile(filepath.Join(dir, row.Logo))
	if err != nil {
		return "fichier introuvable"
	}
	if err := c.uploadLogo(company, row.Logo, data); err != nil {
		return "refusé (" + errText(err) + ")"
	}
	have[key] = true
	return "envoyé"
}

// fileSize is the size of a file in bytes, 0 when it cannot be read.
func fileSize(path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return int(st.Size())
}

func topicCount(b *api.AdminBookResponse) string {
	return strconv.Itoa(b.Counts.Pending + b.Counts.Published + b.Counts.Hidden)
}

func errText(err error) string {
	var he *httpError
	if errors.As(err, &he) {
		return he.Error()
	}
	if errors.Is(err, errUnauthorized) {
		return "session expirée ou compte non admin"
	}
	return err.Error()
}

func writeResults(path string, rows []resultRow) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, _ = f.WriteString(bom)
	w := csv.NewWriter(f)
	w.Comma = ';'
	_ = w.Write([]string{"fichier", "book", "état", "entreprise", "sujets", "logo", "message"})
	for _, r := range rows {
		_ = w.Write([]string{r.File, r.BookID, r.Status, r.Company, r.Topics, r.Logo, r.Message})
	}
	w.Flush()
	return w.Error()
}

// credentials come from ITCHI_ADMIN_EMAIL / ITCHI_ADMIN_PASSWORD, else are asked (the password without echo).
func credentials() (string, string, error) {
	email, password := os.Getenv("ITCHI_ADMIN_EMAIL"), os.Getenv("ITCHI_ADMIN_PASSWORD")
	in := bufio.NewReader(os.Stdin)
	if email == "" {
		fmt.Print("Email admin : ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return "", "", errors.New("email admin manquant")
		}
		email = strings.TrimSpace(line)
	}
	if password == "" {
		fmt.Print("Mot de passe : ")
		if term.IsTerminal(int(os.Stdin.Fd())) {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return "", "", err
			}
			password = string(b)
		} else {
			line, _ := in.ReadString('\n')
			password = strings.TrimSpace(line)
		}
	}
	if email == "" || password == "" {
		return "", "", errors.New("email et mot de passe admin requis")
	}
	return email, password, nil
}
