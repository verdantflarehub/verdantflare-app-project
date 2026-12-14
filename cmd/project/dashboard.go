package main

import (
	"net/http"
	"strings"
)

// Dashboard routes retain the internal service's authentication, strict request
// decoder and existing result/error envelopes. They do not expose general commit.
func registerDashboardAPI(mux *http.ServeMux, internal http.Handler) {
	for _, operation := range []string{"list", "open", "collaboration", "create", "edit", "run_status", "shot_input", "delivery_import", "drama_rewrite_available", "drama_rewrite", "delete", "restore", "lifecycle_status", "use_asset", "commit_status", "publication_prepare", "publication_receipt", "publication_associate", "thumbnail", "review/open", "review/append", "review/status", "crew_task", "crew_task_list", "crew_task_opinions", "character_import", "character_review", "character_cards"} {
		maximum := int64(1 << 20)
		if strings.HasPrefix(operation, "publication_") || operation == "character_cards" {
			maximum = 16 << 10
		}
		mux.HandleFunc("/api/v1/project/"+operation, func(w http.ResponseWriter, r *http.Request) {
			copy := r.Clone(r.Context())
			copy.URL.Path = "/internal/v1/project/" + operation
			if operation == "crew_task" {
				copy.URL.Path = "/internal/v1/project/dashboard_decision"
			}
			copy.Body = http.MaxBytesReader(w, r.Body, maximum)
			internal.ServeHTTP(w, copy)
		})
	}
}
