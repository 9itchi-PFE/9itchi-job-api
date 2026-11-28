package logos

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

func TestCompanyDomain(t *testing.T) {
	text := "Envoyez votre CV à jobs@gmail.com ou rh@pursuit-aero.com. Formulaire : forms.gle/abc. " +
		"Voir www.linkedin.com/company/x et https://careers.pursuitaerospace.com/fr, rapport.pdf, main.js"
	assert.Equal(t, "pursuitaerospace.com", CompanyDomain(text, "Pursuit Aerospace"))
	// Without a name match, the domain named most often wins.
	assert.Equal(t, "acme.com.tn", CompanyDomain("www.acme.com.tn contact@acme.com.tn www.other.tn", "Zeta"))
	assert.Equal(t, "", CompanyDomain("écrivez à moi@gmail.com", "Acme"))
	assert.Equal(t, "", CompanyDomain("", "Acme"))
	// Letters spaced out by the PDF.
	assert.Equal(t, "wevioo.com", CompanyDomain("envoyez à  p f e @ w e v i o o . c o m ou par", "Wevioo"))
	assert.Equal(t, "gtiinfo.com.tn", CompanyDomain("si t e  w eb :  www .gtiin f o . c om. tn  ou", "GTI"))
}

func TestRegistrable(t *testing.T) {
	assert.Equal(t, "acme.com.tn", Registrable("careers.acme.com.tn"))
	assert.Equal(t, "acme.tn", Registrable("rh.acme.tn"))
	assert.Equal(t, "acme.fr", Registrable("acme.fr"))
}

func TestValidDomain(t *testing.T) {
	assert.True(t, ValidDomain("acme.com.tn"))
	for _, d := range []string{"", "acme", "acme.tn:8080", "127.0.0.1", "acme.tn/x", "-acme.tn"} {
		assert.False(t, ValidDomain(d), d)
	}
}

func pngOf(t *testing.T, w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func jpegOf(t *testing.T, side int) []byte {
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, side, side)), nil))
	return buf.Bytes()
}

func fixturePage(t *testing.T) *Page {
	data, err := os.ReadFile("testdata/home.html")
	require.NoError(t, err)
	doc, err := html.Parse(bytes.NewReader(data))
	require.NoError(t, err)
	u, _ := url.Parse("https://acme.tn/fr/")
	return &Page{Domain: "acme.tn", URL: u, Doc: doc}
}

func TestIconLinks(t *testing.T) {
	urls := iconURLs(context.Background(), nil, fixturePage(t))
	assert.Equal(t, []string{"https://cdn.acme.tn/apple.png", "https://acme.tn/favicon-32.png", "https://acme.tn/apple-touch-icon.png"}, urls)
	// The page could not be read: only the usual path is left.
	assert.Equal(t, []string{"https://acme.tn/apple-touch-icon.png"}, iconURLs(context.Background(), nil, &Page{Domain: "acme.tn"}))
}

func TestJSONLDLogos(t *testing.T) {
	assert.Equal(t, []string{"https://acme.tn/img/acme-logo.png"}, jsonLDLogos(context.Background(), nil, fixturePage(t)))
	assert.Nil(t, jsonLDLogos(context.Background(), nil, &Page{Domain: "acme.tn"}))
	assert.Equal(t, []string{"https://a/l.png", "https://a/b.png"}, orgLogos(map[string]any{
		"@type": "NewsArticle", "publisher": map[string]any{"@type": "Organization", "logo": []any{"https://a/l.png", map[string]any{"contentUrl": "https://a/b.png"}}},
	}))
}

func TestManifestIcons(t *testing.T) {
	data, err := os.ReadFile("testdata/site.webmanifest")
	require.NoError(t, err)
	get := func(_ context.Context, u string) ([]byte, string, error) {
		if u == "https://acme.tn/site.webmanifest" {
			return data, u, nil
		}
		return nil, "", errors.New("404")
	}
	assert.Equal(t, []string{"https://acme.tn/android-512.png", "https://acme.tn/icons/maskable", "https://acme.tn/android-192.png"},
		manifestIcons(context.Background(), get, fixturePage(t)))
}

func TestHeaderImages(t *testing.T) {
	assert.Equal(t, []string{"https://acme.tn/brand/header.webp", "https://acme.tn/brand/lazy.jpg", "https://acme.tn/partners/other.png"},
		headerImages(context.Background(), nil, fixturePage(t)))
}

// site serves files by URL; anything else is a 404.
func site(files map[string][]byte) Getter {
	return func(_ context.Context, u string) ([]byte, string, error) {
		if b, ok := files[u]; ok && b != nil {
			return b, u, nil
		}
		return nil, "", errors.New("404")
	}
}

func TestFinderPicksTheLargeIcon(t *testing.T) {
	f := New(site(map[string][]byte{
		"https://acme.tn/":          []byte(`<link rel="icon" href="/small.png" sizes="16x16"><link rel="apple-touch-icon" href="/apple.png">`),
		"https://acme.tn/small.png": pngOf(t, 16, 16),
		"https://acme.tn/apple.png": pngOf(t, 180, 180),
	}))
	c, ok := f.Find(context.Background(), "www.acme.tn", nil)
	require.True(t, ok)
	assert.Equal(t, SourceSite, c.Source)
	assert.Equal(t, "icons", c.Strategy)
	cfg, err := png.DecodeConfig(bytes.NewReader(c.PNG))
	require.NoError(t, err)
	assert.Equal(t, 180, cfg.Width)
}

func TestFinderStrategyOrderAndMinimumSide(t *testing.T) {
	home, err := os.ReadFile("testdata/home.html")
	require.NoError(t, err)
	files := map[string][]byte{
		"https://acme.tn/":                  home,
		"https://acme.tn/img/acme-logo.png": pngOf(t, 300, 40), // JSON-LD logo too thin: skipped
		"https://cdn.acme.tn/apple.png":     pngOf(t, 32, 32),  // too small
		// An icon served without an extension, in JPEG: read from its bytes.
		"https://acme.tn/apple-touch-icon.png": nil,
	}
	f := New(site(files))
	_, ok := f.Find(context.Background(), "acme.tn", nil)
	assert.False(t, ok, "no image of 64 px")

	files["https://www.google.com/s2/favicons?domain=acme.tn&sz=256"] = pngOf(t, 256, 256)
	c, ok := f.Find(context.Background(), "acme.tn", nil)
	require.True(t, ok)
	assert.Equal(t, SourceIconService, c.Source)
	assert.Equal(t, "google", c.Strategy)

	files["https://acme.tn/site.webmanifest"] = []byte(`{"icons":[{"src":"/i/big","sizes":"192x192"}]}`)
	files["https://acme.tn/i/big"] = jpegOf(t, 192)
	c, ok = f.Find(context.Background(), "acme.tn", nil)
	require.True(t, ok)
	assert.Equal(t, "manifest", c.Strategy, "the site comes before the icon services")

	files["https://acme.tn/img/acme-logo.png"] = pngOf(t, 300, 100)
	c, ok = f.Find(context.Background(), "acme.tn", nil)
	require.True(t, ok)
	assert.Equal(t, "json-ld", c.Strategy, "JSON-LD comes first")

	// accept refuses the site's images: the next strategies are tried.
	c, ok = f.Find(context.Background(), "acme.tn", func(c Candidate) bool { return c.Source == SourceIconService })
	require.True(t, ok)
	assert.Equal(t, "google", c.Strategy)
}

func TestFinderNothingUsable(t *testing.T) {
	f := New(func(_ context.Context, u string) ([]byte, string, error) {
		return pngOf(t, 16, 16), u, nil // only tiny favicons, and the page is no HTML
	})
	_, ok := f.Find(context.Background(), "acme.tn", nil)
	assert.False(t, ok)
	_, ok = f.Find(context.Background(), "not a domain", nil)
	assert.False(t, ok)
	_, ok = (*Finder)(nil).Find(context.Background(), "acme.tn", nil)
	assert.False(t, ok)
}

func TestFinderBoundsFetches(t *testing.T) {
	n := 0
	f := New(func(_ context.Context, u string) ([]byte, string, error) {
		n++
		return nil, "", errors.New("404")
	})
	f.MaxFetches = 2
	_, ok := f.Find(context.Background(), "acme.tn", nil)
	assert.False(t, ok)
	assert.Equal(t, 4, n, "2 home pages, then 2 images")
}

func TestDecodeIcon(t *testing.T) {
	small, big := pngOf(t, 16, 16), pngOf(t, 128, 128)
	ico := []byte{0, 0, 1, 0, 2, 0}
	entry := func(size, off int) []byte {
		e := make([]byte, 16)
		e[8], e[9], e[10], e[11] = byte(size), byte(size>>8), byte(size>>16), byte(size>>24)
		e[12], e[13], e[14], e[15] = byte(off), byte(off>>8), byte(off>>16), byte(off>>24)
		return e
	}
	off1 := 6 + 32
	ico = append(ico, entry(len(small), off1)...)
	ico = append(ico, entry(len(big), off1+len(small))...)
	ico = append(ico, small...)
	ico = append(ico, big...)
	img := DecodeIcon(ico)
	require.NotNil(t, img)
	assert.Equal(t, 128, img.Bounds().Dx())
	assert.Equal(t, 64, DecodeIcon(jpegOf(t, 64)).Bounds().Dx())
	assert.Nil(t, DecodeIcon([]byte("not an image")))
	assert.Nil(t, DecodeIcon([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)))
	assert.Nil(t, DecodeIcon([]byte("GIF89a")))
}

func TestCrop(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 1000, 500))
	c := Crop(img, [4]int{100, 100, 300, 400}, 40)
	require.NotNil(t, c)
	// x: 60..340 of 1000 px; y: 60..440 thousandths of 500 px = 30..220.
	assert.Equal(t, image.Rect(0, 0, 280, 190), c.Bounds())
	// The padding stays inside the image.
	assert.Equal(t, image.Rect(0, 0, 50, 25), Crop(img, [4]int{0, 0, 10, 10}, 40).Bounds())
	assert.Equal(t, image.Rect(0, 0, 1000, 500), Crop(img, [4]int{-5, 0, 1200, 1000}, 0).Bounds())
	assert.Nil(t, Crop(img, [4]int{300, 100, 100, 400}, 40), "an inverted box")
	assert.Nil(t, Crop(img, [4]int{100, 100, 100, 400}, 40), "an empty box")
	assert.True(t, Large(Crop(img, [4]int{0, 0, 100, 200}, 0)))
	assert.False(t, Large(Crop(img, [4]int{0, 0, 100, 100}, 0)), "50 px high")
}

func TestGuessDomain(t *testing.T) {
	f := New(func(_ context.Context, u string) ([]byte, string, error) {
		switch u {
		case "https://kpmg.com/":
			return []byte("<title>KPMG Tunisie</title>"), u, nil
		case "https://acme.tn/":
			return []byte("<title>Parked domain</title>"), u, nil
		}
		return nil, "", errors.New("404")
	})
	assert.Equal(t, "kpmg.com", f.GuessDomain(context.Background(), "KPMG"))
	assert.Equal(t, "", f.GuessDomain(context.Background(), "Acme")) // acme.tn exists but is not the company
	assert.Equal(t, "", (*Finder)(nil).GuessDomain(context.Background(), "KPMG"))
}

// pngHeader is the start of a PNG that claims w x h pixels: enough for png.DecodeConfig.
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 17)
	copy(ihdr, "IHDR")
	binary.BigEndian.PutUint32(ihdr[4:], w)
	binary.BigEndian.PutUint32(ihdr[8:], h)
	ihdr[12], ihdr[13] = 8, 6 // 8 bits, RGBA
	out := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d")
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

func TestDecodeICOSkipsAnImageTooLargeToDecode(t *testing.T) {
	bomb, ok := pngHeader(100_000, 100_000), pngOf(t, 96, 96)
	ico := []byte{0, 0, 1, 0, 2, 0}
	entry := func(size, off int) []byte {
		e := make([]byte, 16)
		binary.LittleEndian.PutUint32(e[8:], uint32(size))
		binary.LittleEndian.PutUint32(e[12:], uint32(off))
		return e
	}
	ico = append(ico, entry(len(bomb), 38)...)
	ico = append(ico, entry(len(ok), 38+len(bomb))...)
	ico = append(append(ico, bomb...), ok...)
	img := DecodeIcon(ico)
	require.NotNil(t, img)
	assert.Equal(t, 96, img.Bounds().Dx(), "the 10-gigapixel entry is never decoded")
	assert.Nil(t, DecodeIcon(pngHeader(100_000, 100_000)))
}
