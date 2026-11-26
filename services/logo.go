package services

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg" // JPEG logos are accepted
	"image/png"
	"io"
	"net/http"
	"strings"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/repositories"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // WebP logos are accepted
)

const (
	// MaxLogoBytes is the largest logo the team can send (2 MB); it is stored reduced, far smaller.
	MaxLogoBytes = 2 << 20
	// logoSide is the longest side of a stored logo, in pixels.
	logoSide = 256
	// maxLogoPixels refuses images too large to decode safely (about 4 megapixels: a logo ends at 256 px, and a decoded image takes 4 bytes a pixel).
	maxLogoPixels = 4_000_000
)

// LogoService keeps one logo per company, shown on every offer of that company.
type LogoService interface {
	// GET /public/logos
	List(ctx context.Context) (*api.LogoListResponse, *models.ApiError)
	// GET /public/logos/:key
	Get(ctx context.Context, key string) ([]byte, *models.ApiError)
	// PUT /admin/logos (multipart: company, file)
	Upload(ctx context.Context, adminID, company string, r io.Reader) (*api.LogoItem, *models.ApiError)
	// DELETE /admin/logos?company=
	Delete(ctx context.Context, company string) *models.ApiError
}

type logoService struct {
	repo repositories.LogoRepository
}

func NewLogoService(repo repositories.LogoRepository) LogoService {
	return &logoService{repo: repo}
}

// CompanyKey is how a company is matched to its logo: its name trimmed, in lower case, with single spaces.
func CompanyKey(company string) string {
	return strings.ToLower(strings.Join(strings.Fields(company), " "))
}

func (s *logoService) List(ctx context.Context) (*api.LogoListResponse, *models.ApiError) {
	logos, err := s.repo.List(ctx)
	if err != nil {
		return nil, internalError("logo list", err)
	}
	out := &api.LogoListResponse{Items: make([]api.LogoItem, 0, len(logos))}
	for _, l := range logos {
		out.Items = append(out.Items, api.LogoItem{Company: l.Company, Key: l.CompanyKey, Version: l.UpdatedAt.UnixMicro(), UpdatedAt: l.UpdatedAt})
	}
	return out, nil
}

func (s *logoService) Get(ctx context.Context, key string) ([]byte, *models.ApiError) {
	key = CompanyKey(key)
	if key == "" || len(key) > 200 {
		return nil, badRequest("invalid company")
	}
	data, err := s.repo.Get(ctx, key)
	if errors.Is(err, repositories.ErrNotFound) {
		return nil, notFound("logo")
	}
	if err != nil {
		return nil, internalError("logo read", err)
	}
	return data, nil
}

func (s *logoService) Upload(ctx context.Context, adminID, company string, r io.Reader) (*api.LogoItem, *models.ApiError) {
	company = strings.Join(strings.Fields(company), " ")
	if company == "" || len(company) > 200 {
		return nil, badRequest("company is required (200 characters max)")
	}
	if adminID != "" && !uuidRe.MatchString(adminID) {
		return nil, badRequest("invalid admin id")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxLogoBytes+1))
	if err != nil {
		return nil, badRequest("could not read the logo")
	}
	if len(data) > MaxLogoBytes {
		return nil, &models.ApiError{Code: http.StatusRequestEntityTooLarge, Error: errors.New("logo too large (max 2 MB)")}
	}
	small, apiErr := reducedLogo(data)
	if apiErr != nil {
		return nil, apiErr
	}
	l, err := s.repo.Set(ctx, CompanyKey(company), company, small, adminID)
	if err != nil {
		return nil, internalError("logo save", err)
	}
	return &api.LogoItem{Company: l.Company, Key: l.CompanyKey, Version: l.UpdatedAt.UnixMicro(), UpdatedAt: l.UpdatedAt}, nil
}

func (s *logoService) Delete(ctx context.Context, company string) *models.ApiError {
	key := CompanyKey(company)
	if key == "" || len(key) > 200 {
		return badRequest("invalid company")
	}
	if err := s.repo.Delete(ctx, key); err != nil {
		return internalError("logo delete", err)
	}
	return nil
}

// reducedLogo reads a PNG, JPEG or WebP and fits it in logoSide x logoSide, keeping its shape and its transparency,
// as a PNG. Anything else (an SVG could carry a script), or an image too large to decode, is refused.
func reducedLogo(data []byte) ([]byte, *models.ApiError) {
	isPNG := bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	isJPEG := bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	isWebP := len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	if !isPNG && !isJPEG && !isWebP {
		return nil, badRequest("only PNG, JPEG or WebP logos are accepted")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, badRequest("the logo cannot be read")
	}
	if cfg.Width*cfg.Height > maxLogoPixels {
		return nil, badRequest("the logo is too large in pixels")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, badRequest("the logo cannot be read")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > logoSide || h > logoSide {
		if w >= h {
			w, h = logoSide, max(1, h*logoSide/b.Dx())
		} else {
			w, h = max(1, w*logoSide/b.Dy()), logoSide
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		return nil, internalError("logo encode", err)
	}
	return buf.Bytes(), nil
}
