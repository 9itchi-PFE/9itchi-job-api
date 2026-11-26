package services

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memLogos keeps logos in memory, as the table would.
type memLogos struct {
	data map[string][]byte
	name map[string]string
}

func newMemLogos() *memLogos { return &memLogos{data: map[string][]byte{}, name: map[string]string{}} }

func (m *memLogos) List(context.Context) ([]db.CompanyLogo, error) {
	out := []db.CompanyLogo{}
	for k := range m.data {
		out = append(out, db.CompanyLogo{CompanyKey: k, Company: m.name[k], UpdatedAt: time.Unix(1_800_000_000, 0)})
	}
	return out, nil
}
func (m *memLogos) Get(_ context.Context, key string) ([]byte, error) {
	if d, ok := m.data[key]; ok {
		return d, nil
	}
	return nil, repositories.ErrNotFound
}
func (m *memLogos) Set(_ context.Context, key, company string, data []byte, _ string) (*db.CompanyLogo, error) {
	m.data[key], m.name[key] = data, company
	return &db.CompanyLogo{CompanyKey: key, Company: company, UpdatedAt: time.Unix(1_800_000_000, 0)}, nil
}
func (m *memLogos) Delete(_ context.Context, key string) error { delete(m.data, key); return nil }

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 200, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestCompanyKeyIgnoresCaseAndSpaces(t *testing.T) {
	assert.Equal(t, "safran", CompanyKey("  SAFRAN "))
	assert.Equal(t, "sagemcom tunisie", CompanyKey("Sagemcom   Tunisie"))
}

func TestALogoIsStoredSmallKeepingItsShapeAndSharedByTheSpellingsOfACompany(t *testing.T) {
	repo := newMemLogos()
	svc := NewLogoService(repo)
	ctx := context.Background()

	item, apiErr := svc.Upload(ctx, "11111111-1111-4111-8111-111111111111", " Safran  Tunisie ", bytes.NewReader(pngOf(t, 1200, 400)))
	require.Nil(t, apiErr)
	assert.Equal(t, "Safran Tunisie", item.Company)
	assert.Equal(t, "safran tunisie", item.Key)
	assert.Equal(t, int64(1_800_000_000_000_000), item.Version)

	data, apiErr := svc.Get(ctx, "SAFRAN TUNISIE")
	require.Nil(t, apiErr)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Equal(t, "png", format)
	assert.Equal(t, 256, cfg.Width)
	assert.Equal(t, 85, cfg.Height, "the shape is kept: 1200 x 400 becomes 256 x 85")

	list, apiErr := svc.List(ctx)
	require.Nil(t, apiErr)
	require.Len(t, list.Items, 1)

	require.Nil(t, svc.Delete(ctx, "safran tunisie"))
	_, apiErr = svc.Get(ctx, "safran tunisie")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
}

func TestASmallLogoIsNotEnlarged(t *testing.T) {
	small, apiErr := reducedLogo(pngOf(t, 64, 32))
	require.Nil(t, apiErr)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(small))
	require.NoError(t, err)
	assert.Equal(t, [2]int{64, 32}, [2]int{cfg.Width, cfg.Height})
}

func TestALogoWithTooManyPixelsIsRefused(t *testing.T) {
	_, apiErr := reducedLogo(pngOf(t, 2100, 2100))
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	_, apiErr = reducedLogo(pngOf(t, 2000, 2000))
	assert.Nil(t, apiErr)
}

func TestLogoRefusals(t *testing.T) {
	svc := NewLogoService(newMemLogos())
	ctx := context.Background()
	cases := map[string]struct {
		company string
		data    []byte
		code    int
	}{
		"no company":    {"  ", pngOf(t, 10, 10), http.StatusBadRequest},
		"an SVG":        {"Safran", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), http.StatusBadRequest},
		"a broken PNG":  {"Safran", []byte("\x89PNG\r\n\x1a\nbroken"), http.StatusBadRequest},
		"too large":     {"Safran", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, MaxLogoBytes)...), http.StatusRequestEntityTooLarge},
		"name too long": {strings.Repeat("a", 201), pngOf(t, 10, 10), http.StatusBadRequest},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, apiErr := svc.Upload(ctx, "", c.company, bytes.NewReader(c.data))
			require.NotNil(t, apiErr)
			assert.Equal(t, c.code, apiErr.Code)
		})
	}
	_, apiErr := svc.Upload(ctx, "not-a-uuid", "Safran", bytes.NewReader(pngOf(t, 10, 10)))
	require.NotNil(t, apiErr)
	_, apiErr = svc.Get(ctx, " ")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}
