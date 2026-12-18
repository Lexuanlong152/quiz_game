package quiz

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"goapp/internal/httpx"
)

// Handler phơi Service ra HTTP.
type Handler struct {
	svc   *Service
	admin Guard
	log   *slog.Logger
}

// Guard bọc một handler để chỉ người quản trị được gọi (xem package adminauth).
type Guard interface {
	Wrap(next http.HandlerFunc) http.HandlerFunc
}

// NewHandler tạo Handler mới.
func NewHandler(svc *Service, admin Guard, log *slog.Logger) *Handler {
	return &Handler{svc: svc, admin: admin, log: log}
}

// Register gắn các route của quiz vào mux.
//
// Chỉ danh sách bộ câu hỏi là công khai (trang chủ phòng cần nó, và nó không chứa đáp án).
// Mọi route còn lại cần quyền quản trị: route ghi thì hiển nhiên, còn route đọc câu hỏi
// trả về cả đáp án đúng, để công khai thì người chơi tra được đáp án ngay trong lúc chơi.
func (h *Handler) Register(mux *http.ServeMux) {
	admin := h.admin.Wrap

	mux.HandleFunc("GET /api/v1/quiz-sets", h.listSets)
	mux.HandleFunc("POST /api/v1/quiz-sets", admin(h.createSet))
	mux.HandleFunc("GET /api/v1/quiz-sets/{id}", admin(h.getSet))
	mux.HandleFunc("PATCH /api/v1/quiz-sets/{id}", admin(h.updateSet))
	mux.HandleFunc("DELETE /api/v1/quiz-sets/{id}", admin(h.deleteSet))

	mux.HandleFunc("GET /api/v1/quiz-sets/{id}/questions", admin(h.listQuestions))
	mux.HandleFunc("POST /api/v1/quiz-sets/{id}/questions", admin(h.createQuestion))
	mux.HandleFunc("GET /api/v1/questions/{id}", admin(h.getQuestion))
	mux.HandleFunc("PATCH /api/v1/questions/{id}", admin(h.updateQuestion))
	mux.HandleFunc("DELETE /api/v1/questions/{id}", admin(h.deleteQuestion))
}

// ---- Bộ câu hỏi ----

func (h *Handler) listSets(w http.ResponseWriter, r *http.Request) {
	sets, err := h.svc.ListSets(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sets)
}

func (h *Handler) getSet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	set, err := h.svc.GetSet(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, set)
}

func (h *Handler) createSet(w http.ResponseWriter, r *http.Request) {
	var in SetInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	set, err := h.svc.CreateSet(r.Context(), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/quiz-sets/"+strconv.FormatInt(set.ID, 10))
	httpx.WriteJSON(w, http.StatusCreated, set)
}

func (h *Handler) updateSet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var p SetPatch
	if err := httpx.DecodeJSON(w, r, &p); err != nil {
		h.fail(w, r, err)
		return
	}
	set, err := h.svc.UpdateSet(r.Context(), id, p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, set)
}

func (h *Handler) deleteSet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.svc.DeleteSet(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Câu hỏi ----

func (h *Handler) listQuestions(w http.ResponseWriter, r *http.Request) {
	setID, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	qs, err := h.svc.ListQuestions(r.Context(), setID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, qs)
}

func (h *Handler) getQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q, err := h.svc.GetQuestion(r.Context(), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, q)
}

func (h *Handler) createQuestion(w http.ResponseWriter, r *http.Request) {
	setID, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in QuestionInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	q, err := h.svc.CreateQuestion(r.Context(), setID, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/questions/"+strconv.FormatInt(q.ID, 10))
	httpx.WriteJSON(w, http.StatusCreated, q)
}

func (h *Handler) updateQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var p QuestionPatch
	if err := httpx.DecodeJSON(w, r, &p); err != nil {
		h.fail(w, r, err)
		return
	}
	q, err := h.svc.UpdateQuestion(r.Context(), id, p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, q)
}

func (h *Handler) deleteQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.svc.DeleteQuestion(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pathID đọc {id} trong URL. ID không phải số dương thì coi như không tồn tại.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// fail ánh xạ lỗi sang HTTP response.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var (
		he *httpx.Error
		ve *ValidationError
	)
	switch {
	case errors.As(err, &he):
		httpx.WriteError(w, he.Status, he.Message)
	case errors.As(err, &ve):
		httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": ve.Message,
			"field": ve.Field,
		})
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not found")
	default:
		h.log.ErrorContext(r.Context(), "request failed", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal server error")
	}
}
