package main

import (
	"log"
	"net/http"
	"os"
	"time"
)

const (
	defaultAPIBase = "https://index-translate.bilibili.com/v1"
	defaultModel   = "Index-Translate-35B-A3B"
	healthPath     = "/healthz"
)

var availableModels = []string{"Index-Translate-35B-A3B", "Index-Translate-9B", "Index-Translate-2B"}

func main() {
	handler := newProxyHandler(defaultAPIBase, defaultModel, os.Getenv("INDEX_TRANSLATE_UPSTREAM_PROXY"))
	server := &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("Index-Translate proxy listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
