package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func open(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	// 1 a.m. on the 22nd in India is still the 21st in UTC.
	now := time.Date(2026, 12, 22, 1, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	return NewServer(store, fstest.MapFS{}, func() time.Time { return now })
}

func call(t *testing.T, s *Server, method, path, body string, want int) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	if w.Code != want {
		t.Fatalf("%s %s: %d %s, want %d", method, path, w.Code, w.Body, want)
	}
	return w.Body.String()
}

func TestPlanSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-data.json")
	s := open(t, path)
	call(t, s, "PUT", "/api/materials", `{"name":"Clay","unit":"kg","stock":"3","countedOn":"2026-12-22","leadDays":5}`, 200)
	call(t, s, "PUT", "/api/designs", `{"name":"Mug","makes":1,"lines":[{"materialId":1,"qty":"400","unit":"g","waste":"25"}]}`, 200)
	call(t, s, "PUT", "/api/orders", `{"name":"Cafe","startOn":"2026-12-27","lines":[{"designId":2,"pieces":12}]}`, 200)

	// 12 x 400 g x 1.25 = 6 kg, less 3 kg.
	for _, server := range []*Server{s, open(t, path)} {
		got := call(t, server, "GET", "/api/plan", "", 200)
		for _, want := range []string{`"today":"2026-12-22"`, `"needed":"6"`, `"buy":"3"`, `"orderBy":"2026-12-22"`, `"code":"today"`} {
			if !strings.Contains(got, want) {
				t.Errorf("no %s in %s", want, got)
			}
		}
	}
	if got := call(t, s, "GET", "/api/purchase-list.csv", "", 200); !strings.Contains(got, "Clay,3,kg,2026-12-22") {
		t.Errorf("csv: %s", got)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v, %v", info.Mode(), err)
	}
}

func TestARefusedChangeChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-data.json")
	s := open(t, path)
	call(t, s, "PUT", "/api/materials", `{"name":"Clay","unit":"kg"}`, 200)
	before := call(t, s, "GET", "/api/book", "", 200)
	call(t, s, "PUT", "/api/materials", `{"name":"clay","unit":"kg"}`, 400)
	call(t, s, "PUT", "/api/materials", `{"name":"Bead","unit":"kg","colour":"red"}`, 400)
	call(t, s, "PUT", "/api/orders", `{"name":"X","startOn":"2027-01-01","lines":[{"designId":1,"pieces":1.5}]}`, 400)
	call(t, s, "DELETE", "/api/materials/9", "", 400)
	if after := call(t, s, "GET", "/api/book", "", 200); after != before {
		t.Errorf("before %s\nafter %s", before, after)
	}

	// The disk refuses: memory must not run ahead of the file.
	if err := os.Chmod(filepath.Dir(path), 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(path), 0o700)
	call(t, s, "PUT", "/api/materials", `{"name":"Glaze","unit":"g"}`, 400)
	if after := call(t, s, "GET", "/api/book", "", 200); after != before {
		t.Errorf("an unsaved change is being shown: %s", after)
	}
}

func TestOtherSitesCannotWrite(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "x-data.json"))
	r := httptest.NewRequest("PUT", "/api/materials", strings.NewReader(`{"name":"Clay","unit":"kg"}`))
	r.Header.Set("Origin", "https://elsewhere.example")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("a page on another site got %d", w.Code)
	}
}

func TestADamagedFileStopsTheProgram(t *testing.T) {
	for _, raw := range []string{"", "{", `{"nextId":2,"materials":[{"id":1,"name":"Clay","unit":"hank"}]}`, `{"newer":1}`} {
		path := filepath.Join(t.TempDir(), "x-data.json")
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("opened %q as if it were fine", raw)
		}
	}
}
