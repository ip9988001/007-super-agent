package main

import (
	"flag"
	"log"

	"007-super-agent/internal/registry"
)

func main() {
	dataDir := flag.String("data", "data", "")
	flag.Parse()
	reg, err := registry.Load(*dataDir)
	if err != nil {
		log.Fatalf("load: %v", err)
	}
	n := 0
	for _, e := range reg.AllEntries() {
		if err := reg.UpdateEntry(*e); err != nil {
			log.Printf("skip %s: %v", e.ToolID, err)
			continue
		}
		n++
	}
	log.Printf("l3 regenerated: %d", n)
}
