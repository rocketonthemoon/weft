// Command api serves the trips that the web app shows.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

type trip struct {
	ID      string `json:"id"`
	Departs string `json:"departs"`
	Arrives string `json:"arrives"`
	Vessel  string `json:"vessel"`
	Price   int    `json:"price"`
}

var trips = []trip{
	{"1042", "08:15", "09:20", "Fast ferry", 18},
	{"1043", "11:40", "13:35", "Car ferry", 9},
	{"1044", "17:05", "18:10", "Fast ferry", 18},
}

func main() {
	http.HandleFunc("GET /trips", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(trips)
	})
	addr := "localhost:8080"
	if p := os.Getenv("API_PORT"); p != "" {
		addr = "localhost:" + p
	}
	log.Printf("API listening on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
