package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/craft-order-material-requirement-reorder/internal/bom"
)

const maxBodyBytes = 1 << 20

// Server is the page and its JSON API over one Store.
type Server struct {
	store *Store
	now   func() time.Time
	next  http.Handler
}

// NewServer builds the router. now is the clock, so tests can fix the day.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, now: now}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(ui))
	mux.HandleFunc("GET /api/book", s.handleBook)
	mux.HandleFunc("GET /api/plan", s.handlePlan)
	mux.HandleFunc("GET /api/purchase-list.csv", s.handleCSV)
	mux.HandleFunc("PUT /api/materials", handlePut(s, func(b *bom.Book, m bom.Material) (bom.Material, error) {
		return b.PutMaterial(m, s.today())
	}))
	mux.HandleFunc("PUT /api/designs", handlePut(s, (*bom.Book).PutDesign))
	mux.HandleFunc("PUT /api/orders", handlePut(s, (*bom.Book).PutOrder))
	mux.HandleFunc("DELETE /api/materials/{id}", s.handleDelete((*bom.Book).DeleteMaterial))
	mux.HandleFunc("DELETE /api/designs/{id}", s.handleDelete((*bom.Book).DeleteDesign))
	mux.HandleFunc("DELETE /api/orders/{id}", s.handleDelete((*bom.Book).DeleteOrder))
	// Another page open in the same browser must not be able to change the book.
	s.next = http.NewCrossOriginProtection().Handler(mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.next.ServeHTTP(w, r)
}

// today is the calendar day on this machine, held as midnight UTC so that
// counting days never crosses a clock change.
func (s *Server) today() time.Time {
	y, m, d := s.now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Server) handleBook(w http.ResponseWriter, _ *http.Request) {
	s.store.Read(func(b *bom.Book) {
		writeJSON(w, http.StatusOK, map[string]any{
			"book": b, "units": bom.Units, "today": s.today().Format("2006-01-02"), "dataFile": s.store.Path(),
		})
	})
}

func (s *Server) plan() (p bom.Plan, err error) {
	s.store.Read(func(b *bom.Book) { p, err = b.Plan(s.today()) })
	return p, err
}

func (s *Server) handlePlan(w http.ResponseWriter, _ *http.Request) {
	p, err := s.plan()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleCSV(w http.ResponseWriter, _ *http.Request) {
	p, err := s.plan()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "purchase-list-"+p.Today+".csv"))
	_ = p.WriteCSV(w) // the status line has gone; a broken download can only be repeated
}

func handlePut[T any](s *Server, put func(*bom.Book, T) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var item T
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&item); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %w", err))
			return
		}
		if err := s.store.Write(func(b *bom.Book) (err error) { item, err = put(b, item); return err }); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	}
}

func (s *Server) handleDelete(remove func(*bom.Book, int) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err == nil {
			err = s.store.Write(func(b *bom.Book) error { return remove(b, id) })
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"deleted": id})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
