// Command importbooks imports a folder of PFE book PDFs into 9itchi, with each company's logo.
//
// It works in two steps, so the admin checks what will be sent before anything reaches the site:
//
//	importbooks plan -dir "C:\...\PFE-Books-2027-complet"
//	    reads every PDF of the folder (not its subfolders), guesses the company from the file name, finds the
//	    company's website in the PDF and its logo there, and writes import-plan.csv and logos-detectes/ in the folder.
//	    Nothing is sent. Open the CSV, fix a company name or a logo, set « importer » to non for a file to skip.
//	    The files listed in deja-sur-le-site.txt (one name per line) are planned « non » without being read.
//
//	importbooks run -dir "C:\...\PFE-Books-2027-complet"
//	    sends each planned PDF to POST /admin/books/import (one at a time, waiting for the reading to finish),
//	    then the logo to PUT /admin/logos under the company name of the book, and writes import-results.csv.
//	    A PDF already on the site is skipped: same file name, or the same PDF under another name (same size), so a
//	    run can be started again after a failure. A PDF whose company already has a book there (« Orange » and
//	    « Orange Tunisie » match) is not sent either and is reported; -same-company sends it anyway.
//
// The admin account comes from ITCHI_ADMIN_EMAIL and ITCHI_ADMIN_PASSWORD (asked for when unset). Passwords and
// tokens are never printed.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

const usage = `importbooks plan|run [flags]

  plan   read the folder and write import-plan.csv (nothing is sent)
  run    import what import-plan.csv says, then write import-results.csv

Flags:
`

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "plan" && os.Args[1] != "run") {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dir := fs.String("dir", ".", "folder that holds the PDF books")
	site := fs.String("site", "https://9itchi-pfe.com", "the 9itchi site; its API is under /api/<service>")
	jobURL := fs.String("job-url", "", "job-api base URL (default <site>/api/job), e.g. http://localhost:8084")
	accountURL := fs.String("account-url", "", "account-api base URL (default <site>/api/account), e.g. http://localhost:8081")
	noWeb := fs.Bool("no-web", false, "plan: do not look for logos on the companies' websites")
	replaceLogos := fs.Bool("replace-logos", false, "run: replace a logo the site already has for that company")
	wait := fs.Duration("wait", 10*time.Minute, "run: how long to wait for one book to be read")
	sameCompany := fs.Bool("same-company", false, "run: import a PDF even when the site already has a book of its company")
	limit := fs.Int("limit", 0, "run: import at most this many books (0 = all)")
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	_ = fs.Parse(os.Args[2:])

	var err error
	switch cmd {
	case "plan":
		err = runPlan(*dir, !*noWeb, os.Stdout)
	case "run":
		job, account := *jobURL, *accountURL
		if job == "" {
			job = *site + "/api/job"
		}
		if account == "" {
			account = *site + "/api/account"
		}
		err = runImport(*dir, runOptions{JobURL: job, AccountURL: account, ReplaceLogos: *replaceLogos, Wait: *wait, Limit: *limit, SameCompany: *sameCompany}, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}
