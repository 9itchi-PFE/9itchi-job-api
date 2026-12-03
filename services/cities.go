package services

import "strings"

// The city of an offer, as students pick it (« Villes »), is the governorate seat of the place it names, so that
// « lac 1, Tunis », « Grand Tunis » and « Les Berges du Lac » are all Tunis, « Hammam Sousse » and « Enfidha » are
// Sousse, and « Z.I. Menzel Jemil — 7080 Bizerte — Tunisie » is Bizerte. Remote offers are « Télétravail »; offers
// that name a place abroad are « À l'étranger ». A location that names nothing usable has no city.
const (
	cityRemote = "Télétravail"
	cityAbroad = "À l'étranger"
)

// governorates names the seat of each Tunisian governorate as it is shown.
var governorates = map[string]string{
	"tunis": "Tunis", "ariana": "Ariana", "ben-arous": "Ben Arous", "manouba": "Manouba", "nabeul": "Nabeul",
	"zaghouan": "Zaghouan", "bizerte": "Bizerte", "beja": "Béja", "jendouba": "Jendouba", "le-kef": "Le Kef",
	"siliana": "Siliana", "sousse": "Sousse", "monastir": "Monastir", "mahdia": "Mahdia", "sfax": "Sfax",
	"kairouan": "Kairouan", "kasserine": "Kasserine", "sidi-bouzid": "Sidi Bouzid", "gabes": "Gabès",
	"medenine": "Médenine", "tataouine": "Tataouine", "gafsa": "Gafsa", "tozeur": "Tozeur", "kebili": "Kébili",
}

// localities are Tunisian places (as Slug writes them) and the governorate they belong to. Longer names are tried
// first, so « menzel-bourguiba » is Bizerte before « menzel » could match anything.
var localities = map[string]string{
	"grand-tunis": "tunis", "lac": "tunis", "berges-du-lac": "tunis", "la-marsa": "tunis", "marsa": "tunis",
	"carthage": "tunis", "la-goulette": "tunis", "el-manar": "tunis", "bhar-lazreg": "tunis", "aouina": "tunis",
	"charguia": "tunis", "montplaisir": "tunis", "centre-urbain-nord": "tunis", "le-bardo": "tunis", "bardo": "tunis",
	"menzah": "ariana", "el-menzah": "ariana", "la-soukra": "ariana", "soukra": "ariana", "el-ghazela": "ariana",
	"ghazela": "ariana", "raoued": "ariana", "technopole-el-ghazala": "ariana", "el-ghazala": "ariana",
	"megrine": "ben-arous", "rades": "ben-arous", "ezzahra": "ben-arous", "hammam-lif": "ben-arous",
	"mohamedia": "ben-arous", "fouchana": "ben-arous", "el-mourouj": "ben-arous", "sidi-rzig": "ben-arous",
	"bou-mhel": "ben-arous", "naassen": "ben-arous", "den-den": "manouba", "oued-ellil": "manouba",
	"tebourba": "manouba", "hammamet": "nabeul", "soliman": "nabeul", "grombalia": "nabeul", "dhari": "nabeul",
	"menzel-temime": "nabeul", "korba": "nabeul", "kelibia": "nabeul", "beni-khalled": "nabeul",
	"bou-argoub": "nabeul", "menzel-bouzelfa": "nabeul", "el-fahs": "zaghouan", "menzel-jemil": "bizerte",
	"menzel-bourguiba": "bizerte", "mateur": "bizerte", "ras-jebel": "bizerte", "utique": "bizerte",
	"testour": "beja", "medjez-el-bab": "beja", "hammam-sousse": "sousse", "enfidha": "sousse", "sahloul": "sousse",
	"msaken": "sousse", "akouda": "sousse", "kalaa-kebira": "sousse", "port-el-kantaoui": "sousse",
	"ksar-hellal": "monastir", "moknine": "monastir", "jemmal": "monastir", "skanes": "monastir",
	"ksibet-el-mediouni": "monastir", "teboulba": "monastir", "bekalta": "monastir", "chebba": "mahdia",
	"la-chebba": "mahdia", "el-jem": "mahdia", "ksour-essef": "mahdia", "sakiet-ezzit": "sfax", "thyna": "sfax",
	"sakiet-eddaier": "sfax", "zarzis": "medenine", "djerba": "medenine", "houmt-souk": "medenine",
	"ben-guerdane": "medenine", "metlaoui": "gafsa", "nefta": "tozeur", "douz": "kebili",
}

// remoteWords say the offer is done from home.
var remoteWords = []string{"remote", "teletravail", "a-distance", "anywhere", "worldwide", "homeoffice", "home-office",
	"home-based", "full-remote"}

// abroadWords name countries and regions other than Tunisia.
var abroadWords = []string{"france", "europe", "usa", "us-only", "united-states", "canada", "uk", "united-kingdom",
	"germany", "allemagne", "spain", "espagne", "portugal", "italy", "italie", "ireland", "netherlands", "pays-bas",
	"belgique", "belgium", "suisse", "switzerland", "zurich", "sweden", "poland", "finland", "israel", "india",
	"brazil", "latam", "latin-america", "americas", "asia", "apac", "emea", "malaysia", "singapore", "hong-kong",
	"maroc", "morocco", "algerie", "algeria", "qatar", "dubai", "emirates", "saudi", "paris", "lyon", "toulouse",
	"bordeaux", "marseille", "lille", "nantes", "nice", "grenoble", "idf", "ile-de-france", "normandie", "berlin",
	"london", "toronto", "montreal", "utrecht", "merignac", "limoges"}

// localityKeys are the keys of localities and governorates, longest first.
var localityKeys = func() []string {
	keys := make([]string, 0, len(localities)+len(governorates))
	for k := range localities {
		keys = append(keys, k)
	}
	for k := range governorates {
		keys = append(keys, k)
	}
	// Longest first; equal lengths in a fixed order.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && (len(keys[j]) > len(keys[j-1]) || (len(keys[j]) == len(keys[j-1]) && keys[j] < keys[j-1])); j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}()

// hasWord says whether the slug s holds w as whole dash-separated words.
func hasWord(s, w string) bool {
	return strings.Contains("-"+s+"-", "-"+w+"-")
}

// cityOf is the city students pick an offer by: the governorate seat of the first Tunisian place its location names
// (the earliest in the text), else « Télétravail » for remote work, else « À l'étranger » for a place abroad, else ""
// (Tunisia as a whole, a site name, a number).
func cityOf(location string) string {
	s := Slug(location)
	if s == "" {
		return ""
	}
	best, at := "", -1
	for _, k := range localityKeys {
		i := strings.Index("-"+s+"-", "-"+k+"-")
		if i < 0 || (at >= 0 && i >= at) {
			continue
		}
		gov := k
		if g, ok := localities[k]; ok {
			gov = g
		}
		best, at = governorates[gov], i
	}
	if best != "" {
		return best
	}
	for _, w := range remoteWords {
		if hasWord(s, w) {
			return cityRemote
		}
	}
	for _, w := range abroadWords {
		if hasWord(s, w) {
			return cityAbroad
		}
	}
	return ""
}

// countryNames name the country of a place abroad, the way students read it.
var countryNames = map[string]string{
	"france": "France", "paris": "France", "lyon": "France", "toulouse": "France", "bordeaux": "France",
	"marseille": "France", "lille": "France", "nantes": "France", "nice": "France", "grenoble": "France",
	"idf": "France", "ile-de-france": "France", "normandie": "France", "merignac": "France", "limoges": "France",
	"usa": "États-Unis", "us-only": "États-Unis", "united-states": "États-Unis", "canada": "Canada",
	"toronto": "Canada", "montreal": "Canada", "uk": "Royaume-Uni", "united-kingdom": "Royaume-Uni",
	"london": "Royaume-Uni", "germany": "Allemagne", "allemagne": "Allemagne", "berlin": "Allemagne",
	"spain": "Espagne", "espagne": "Espagne", "portugal": "Portugal", "italy": "Italie", "italie": "Italie",
	"ireland": "Irlande", "netherlands": "Pays-Bas", "pays-bas": "Pays-Bas", "utrecht": "Pays-Bas",
	"belgique": "Belgique", "belgium": "Belgique", "suisse": "Suisse", "switzerland": "Suisse", "zurich": "Suisse",
	"sweden": "Suède", "poland": "Pologne", "finland": "Finlande", "israel": "Israël", "india": "Inde",
	"brazil": "Brésil", "malaysia": "Malaisie", "singapore": "Singapour", "hong-kong": "Hong Kong",
	"maroc": "Maroc", "morocco": "Maroc", "algerie": "Algérie", "algeria": "Algérie", "qatar": "Qatar",
	"dubai": "Émirats arabes unis", "emirates": "Émirats arabes unis", "saudi": "Arabie saoudite",
}

// countryTunisia is the country of an offer in Tunisia.
const countryTunisia = "Tunisie"

// countryCodes is the ISO 3166-1 alpha-2 code of each country countryNameOf names, for the offers' structured data.
var countryCodes = map[string]string{
	countryTunisia: "TN", "France": "FR", "États-Unis": "US", "Canada": "CA", "Royaume-Uni": "GB", "Allemagne": "DE",
	"Espagne": "ES", "Portugal": "PT", "Italie": "IT", "Irlande": "IE", "Pays-Bas": "NL", "Belgique": "BE",
	"Suisse": "CH", "Suède": "SE", "Pologne": "PL", "Finlande": "FI", "Israël": "IL", "Inde": "IN", "Brésil": "BR",
	"Malaisie": "MY", "Singapour": "SG", "Hong Kong": "HK", "Maroc": "MA", "Algérie": "DZ", "Qatar": "QA",
	"Émirats arabes unis": "AE", "Arabie saoudite": "SA",
}

// countryCodeOf is the ISO code of the country an offer's location names (countryNameOf), "" when none is known.
func countryCodeOf(location string) string {
	return countryCodes[countryNameOf(location)]
}

// countryNameOf is the country an offer's location names: « Tunisie » for a Tunisian place (or the word Tunisia), else
// the country of the first place abroad it knows, else "" (remote work, a region such as Europe, nothing known).
func countryNameOf(location string) string {
	switch cityOf(location) {
	case "", cityAbroad:
	case cityRemote:
		return ""
	default:
		return countryTunisia
	}
	s := Slug(location)
	if hasWord(s, "tunisie") || hasWord(s, "tunisia") {
		return countryTunisia
	}
	best, at := "", -1
	for w, c := range countryNames {
		i := strings.Index("-"+s+"-", "-"+w+"-")
		if i >= 0 && (at < 0 || i < at || (i == at && c < best)) {
			best, at = c, i
		}
	}
	return best
}
