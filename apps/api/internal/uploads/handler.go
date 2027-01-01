package uploads

import (
	"errors"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/auth"
	"github.com/restaurant-saas/api/internal/httpx"
	"github.com/restaurant-saas/api/internal/tenantcontext"
)

// maxUploadBodyBytes bounds the multipart body: the image limit plus room for
// the multipart framing.
const maxUploadBodyBytes = MaxImageBytes + (1 << 20)

// Handler exposes the menu image upload endpoint.
type Handler struct {
	service *Service
}

// NewHandler constructs the uploads handler.
func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

type presignRequest struct {
	OutletID    string `json:"outletId"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	FileName    string `json:"fileName"`
}

// Presign handles POST /api/v1/merchant/uploads/presign. It returns a short-lived
// presigned PUT URL; the object key is always generated server-side.
func (h *Handler) Presign(w http.ResponseWriter, r *http.Request) {
	var req presignRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	upload, err := h.service.Presign(r.Context(), scope, principal.UserID, PresignInput{
		OutletID:    req.OutletID,
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, upload)
}

// logoPresignRequest is the body of a merchant logo presign request. The tenant
// comes from the validated scope, never the client. FileName is accepted for
// client compatibility (the same shape as the menu presign) and never used to
// build the key.
type logoPresignRequest struct {
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	FileName    string `json:"fileName"`
}

// PresignLogo handles POST /api/v1/merchant/uploads/logo/presign.
func (h *Handler) PresignLogo(w http.ResponseWriter, r *http.Request) {
	var req logoPresignRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	upload, err := h.service.PresignLogo(r.Context(), scope, principal.UserID, PresignLogoInput{
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, upload)
}

// UploadLocal handles POST /api/v1/merchant/uploads/menu-image: the second step
// of the local storage flow. The outlet and object key come from the presign
// step; the image itself is validated again here and written to the local
// filesystem.
func (h *Handler) UploadLocal(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	file, ok := receiveLocalImage(w, r)
	if !ok {
		return
	}
	defer file.Close()
	defer clearMultipart(r)

	uploaded, err := h.service.SaveLocal(r.Context(), scope, principal.UserID, SaveInput{
		OutletID:  r.URL.Query().Get("outletId"),
		ObjectKey: r.URL.Query().Get("key"),
		File:      file,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, uploaded)
}

// UploadLogoLocal handles POST /api/v1/merchant/uploads/logo: the local storage
// counterpart for the merchant logo.
func (h *Handler) UploadLogoLocal(w http.ResponseWriter, r *http.Request) {
	scope := tenantcontext.MustFromContext(r.Context())
	principal, _ := auth.PrincipalFromContext(r.Context())

	file, ok := receiveLocalImage(w, r)
	if !ok {
		return
	}
	defer file.Close()
	defer clearMultipart(r)

	uploaded, err := h.service.SaveLogoLocal(r.Context(), scope, principal.UserID, SaveLogoInput{
		ObjectKey: r.URL.Query().Get("key"),
		File:      file,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, uploaded)
}

// PresignPlatformLogo handles POST /api/v1/platform/uploads/logo/presign. The
// platform branding logo belongs to the platform, so no tenant scope applies;
// the route is gated behind RequirePlatformAdmin.
func (h *Handler) PresignPlatformLogo(w http.ResponseWriter, r *http.Request) {
	var req logoPresignRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	principal, _ := auth.PrincipalFromContext(r.Context())

	upload, err := h.service.PresignPlatformLogo(r.Context(), principal.UserID, PresignLogoInput{
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, upload)
}

// UploadPlatformLogoLocal handles POST /api/v1/platform/uploads/platform-logo:
// the local storage counterpart for the platform branding logo.
func (h *Handler) UploadPlatformLogoLocal(w http.ResponseWriter, r *http.Request) {
	principal, _ := auth.PrincipalFromContext(r.Context())

	file, ok := receiveLocalImage(w, r)
	if !ok {
		return
	}
	defer file.Close()
	defer clearMultipart(r)

	uploaded, err := h.service.SavePlatformLogoLocal(r.Context(), principal.UserID, SaveLogoInput{
		ObjectKey: r.URL.Query().Get("key"),
		File:      file,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, uploaded)
}

// PresignAvatar handles POST /api/v1/auth/avatar/presign. An avatar belongs to
// the authenticated user, so the route carries no tenant scope; the key is
// scoped to the caller's own user id.
func (h *Handler) PresignAvatar(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	var req logoPresignRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	upload, err := h.service.PresignAvatar(r.Context(), principal.UserID, PresignLogoInput{
		ContentType: req.ContentType,
		SizeBytes:   req.SizeBytes,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.OK(w, upload)
}

// UploadAvatarLocal handles POST /api/v1/auth/uploads/avatar: the local storage
// counterpart for a user avatar. The client then records the returned object key
// with the account settings endpoint.
func (h *Handler) UploadAvatarLocal(w http.ResponseWriter, r *http.Request) {
	principal, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.Unauthorized("Autentikasi diperlukan"))
		return
	}

	file, ok := receiveLocalImage(w, r)
	if !ok {
		return
	}
	defer file.Close()
	defer clearMultipart(r)

	uploaded, err := h.service.SaveAvatarLocal(r.Context(), principal.UserID, SaveLogoInput{
		ObjectKey: r.URL.Query().Get("key"),
		File:      file,
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	httpx.Created(w, uploaded)
}

// receiveLocalImage parses the multipart body of a local upload and returns the
// uploaded file. On failure it writes the error response and reports false.
func receiveLocalImage(w http.ResponseWriter, r *http.Request) (multipart.File, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBodyBytes)
	if err := r.ParseMultipartForm(maxUploadBodyBytes); err != nil {
		var oversized *http.MaxBytesError
		issue := "berkas gambar tidak dapat dibaca"
		if errors.As(err, &oversized) {
			issue = "ukuran gambar maksimal 5 MB"
		}
		httpx.Fail(w, r, apperr.Validation("Request tidak valid", apperr.Detail{Field: "file", Issue: issue}))
		return nil, false
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.Fail(w, r, apperr.Validation("Request tidak valid",
			apperr.Detail{Field: "file", Issue: "berkas gambar wajib diunggah"}))
		return nil, false
	}
	return file, true
}

// clearMultipart removes the temporary files ParseMultipartForm may have spilled
// to disk.
func clearMultipart(r *http.Request) {
	if r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

// ServeImage handles GET /api/v1/public/uploads/*. It is unauthenticated
// because guest menus render the same images; only object keys this API
// generated are served, so the route can never read an arbitrary file.
func (h *Handler) ServeImage(w http.ResponseWriter, r *http.Request) {
	reader, contentType, err := h.service.Open(chi.URLParam(r, "*"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer reader.Close()

	// Generated object keys are immutable, so the response can be cached hard.
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, reader)
}
