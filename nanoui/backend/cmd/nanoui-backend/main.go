package main

import (
	"log"
	"net/http"
	"os"

	"github.com/kobeyoung81/nanosec/nanoui/backend/internal/api"
	"github.com/kobeyoung81/nanosec/nanoui/backend/internal/store"
)

func main() {
	addr := os.Getenv("NANOUI_BACKEND_ADDR")
	if addr == "" {
		addr = ":8088"
	}
	dsn := os.Getenv("NANOUI_BACKEND_MYSQL_DSN")
	nanoauthURL := os.Getenv("NANOUI_BACKEND_NANOAUTH_URL")

	var st *store.Store
	var err error
	if dsn != "" {
		st, err = store.New(dsn)
		if err != nil {
			log.Printf("mysql store unavailable, running in demo mode: %v", err)
		}
	}

	handler := api.New(st, nanoauthURL)
	log.Printf("nanoui-backend listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
