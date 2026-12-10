package main

import (
	"context"
	"github.com/yz1qaq/asterflow/classroom/scenariodb"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/yz1qaq/asterflow/projects/insurance/internal/httpapi"
	"github.com/yz1qaq/asterflow/projects/insurance/internal/service"
)

func main() {
	addr := os.Getenv("INSURANCE_ADDR")
	if addr == "" {
		addr = ":8092"
	}
	handler := httpapi.New(service.NewSeeded())
	if url := os.Getenv("SCENARIO_DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		db, err := scenariodb.Open(ctx, url, service.Seed, func(data []byte) (scenariodb.Dataset, http.Handler, error) {
			state, err := service.Load(data)
			if err != nil {
				return nil, nil, err
			}
			return state, httpapi.New(state), nil
		}, "/tools/approve_underwriting", "/tools/hold_claim_payment", "/tools/request_additional_documents", "/tools/approve_claim", "/tools/open_fraud_investigation")
		cancel()
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
		handler = db
	}
	log.Printf("insurance simulator listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatal(err)
	}
}
