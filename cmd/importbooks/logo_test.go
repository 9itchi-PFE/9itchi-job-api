package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompanyDomain(t *testing.T) {
	text := "Envoyez votre CV à jobs@gmail.com ou rh@pursuit-aero.com. Formulaire : forms.gle/abc. " +
		"Voir www.linkedin.com/company/x et https://careers.pursuitaerospace.com/fr, rapport.pdf, main.js"
	assert.Equal(t, "pursuitaerospace.com", companyDomain(text, "Pursuit Aerospace"))
	// Without a name match, the domain named most often wins.
	assert.Equal(t, "acme.com.tn", companyDomain("www.acme.com.tn contact@acme.com.tn www.other.tn", "Zeta"))
	assert.Equal(t, "", companyDomain("écrivez à moi@gmail.com", "Acme"))
	assert.Equal(t, "", companyDomain("", "Acme"))
	// Letters spaced out by the PDF.
	assert.Equal(t, "wevioo.com", companyDomain("envoyez à  p f e @ w e v i o o . c o m ou par", "Wevioo"))
	assert.Equal(t, "gtiinfo.com.tn", companyDomain("si t e  w eb :  www .gtiin f o . c om. tn  ou", "GTI"))
}

func TestRegistrable(t *testing.T) {
	assert.Equal(t, "acme.com.tn", registrable("careers.acme.com.tn"))
	assert.Equal(t, "acme.tn", registrable("rh.acme.tn"))
	assert.Equal(t, "acme.fr", registrable("acme.fr"))
}

func pngOf(t *testing.T, side int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestIconLinks(t *testing.T) {
	page := []byte(`<html><head>
		<link rel="icon" href="/favicon-32.png" sizes="32x32">
		<link rel="icon" type="image/svg+xml" href="/icon.svg">
		<link rel="apple-touch-icon" href="https://cdn.acme.tn/apple.png" sizes="180x180">
		<link rel="mask-icon" href="/mask.png">
	</head></html>`)
	c := iconLinks(page, "https://acme.tn/fr/")
	require.Len(t, c, 2)
	urls := []string{c[0].URL, c[1].URL}
	assert.Contains(t, urls, "https://acme.tn/favicon-32.png")
	assert.Contains(t, urls, "https://cdn.acme.tn/apple.png")
}

func TestLogoFinderPicksTheLargeIcon(t *testing.T) {
	files := map[string][]byte{
		"https://acme.tn/":                     []byte(`<link rel="icon" href="/small.png" sizes="16x16"><link rel="apple-touch-icon" href="/apple.png">`),
		"https://acme.tn/small.png":            pngOf(t, 16),
		"https://acme.tn/apple.png":            pngOf(t, 180),
		"https://acme.tn/apple-touch-icon.png": nil,
	}
	f := &logoFinder{enabled: true, get: func(u string) ([]byte, string, error) {
		if b, ok := files[u]; ok && b != nil {
			return b, u, nil
		}
		return nil, "", errors.New("404")
	}}
	img, source := f.find("acme.tn")
	require.NotNil(t, img)
	assert.Equal(t, "site acme.tn", source)
	cfg, err := png.DecodeConfig(bytes.NewReader(img))
	require.NoError(t, err)
	assert.Equal(t, 180, cfg.Width)
}

func TestLogoFinderNothingUsable(t *testing.T) {
	f := &logoFinder{enabled: true, get: func(u string) ([]byte, string, error) {
		return pngOf(t, 16), u, nil // only tiny favicons, and the page is no HTML
	}}
	img, _ := f.find("acme.tn")
	assert.Nil(t, img)

	off := &logoFinder{enabled: false}
	img, _ = off.find("acme.tn")
	assert.Nil(t, img)
}

func TestDecodeICOKeepsLargestPNG(t *testing.T) {
	small, big := pngOf(t, 16), pngOf(t, 128)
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
	img := decodeIcon(ico)
	require.NotNil(t, img)
	assert.Equal(t, 128, img.Bounds().Dx())
	assert.Nil(t, decodeIcon([]byte("not an image")))
}

func TestGuessDomain(t *testing.T) {
	f := &logoFinder{enabled: true, get: func(u string) ([]byte, string, error) {
		switch u {
		case "https://kpmg.com/":
			return []byte("<title>KPMG Tunisie</title>"), u, nil
		case "https://acme.tn/":
			return []byte("<title>Parked domain</title>"), u, nil
		}
		return nil, "", errors.New("404")
	}}
	assert.Equal(t, "kpmg.com", f.guessDomain("KPMG"))
	assert.Equal(t, "", f.guessDomain("Acme")) // acme.tn exists but is not the company
	assert.Equal(t, "", (&logoFinder{}).guessDomain("KPMG"))
}
