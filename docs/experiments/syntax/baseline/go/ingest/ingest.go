// Package ingest accepts sensor readings as JSON and stores each key once.
package ingest

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type Reading struct {
	Key    string  `json:"key"`
	Sensor string  `json:"sensor"`
	Value  float64 `json:"value"`
	At     int     `json:"at"`
}

type Store interface {
	Has(key string) (bool, error)
	Insert(key string, r Reading) error
}

func validate(r Reading) error {
	if len(r.Key) < 1 || len(r.Key) > 64 || r.Sensor == "" || r.At < 0 {
		return fmt.Errorf("invalid reading %q", r.Key)
	}
	return nil
}

// Handler writes each new reading once and skips keys the store already has.
func Handler(store Store) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var readings []Reading
		if err := json.NewDecoder(req.Body).Decode(&readings); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		written, skipped := 0, 0
		for _, r := range readings {
			if err := validate(r); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			has, err := store.Has(r.Key)
			if err == nil && !has {
				err = store.Insert(r.Key, r)
			}
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if has {
				skipped++
			} else {
				written++
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"written": written, "skipped": skipped})
	}
}

// writeJSON sends a status code and a JSON body.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
