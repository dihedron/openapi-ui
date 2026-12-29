// The example of the guide: a small API with its page.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"
)

type note struct {
	Text string `json:"text"`
}

// api is the API that openapi.yaml describes.
func api() http.Handler {
	var lock sync.Mutex
	notes := []note{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/notes", func(w http.ResponseWriter, _ *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(notes); err != nil {
			log.Printf("the answer: %v", err)
		}
	})
	mux.HandleFunc("POST /api/notes", func(w http.ResponseWriter, r *http.Request) {
		var n note
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&n)
		if err != nil || n.Text == "" {
			http.Error(w, "not a note", http.StatusBadRequest)
			return
		}
		lock.Lock()
		defer lock.Unlock()
		notes = append(notes, n)
		w.WriteHeader(http.StatusCreated)
	})
	return mux
}

// tag::routes[]
func routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", api())
	mux.Handle("GET /api-ui/", apiUI())
	return mux
}

// end::routes[]

func main() {
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Print("the page is at http://127.0.0.1:8080/api-ui/")
	log.Fatal(server.ListenAndServe())
}
