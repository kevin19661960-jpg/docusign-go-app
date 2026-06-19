package main

import (
	"log"
	"net/http"
	"os"

	"docusign-app/handlers"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()

	// Static files
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	// Pages
	mux.HandleFunc("/", handlers.Home)
	mux.HandleFunc("/auth/login", handlers.Login)
	mux.HandleFunc("/auth/callback", handlers.OAuthCallback)
	mux.HandleFunc("/auth/logout", handlers.Logout)
	mux.HandleFunc("/envelopes", handlers.ListEnvelopes)
	mux.HandleFunc("/envelopes/send", handlers.SendEnvelope)
	mux.HandleFunc("/envelopes/status", handlers.EnvelopeStatus)

	log.Printf("DocuSign app running on http://localhost:%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
