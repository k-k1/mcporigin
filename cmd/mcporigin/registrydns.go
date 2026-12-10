package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/k-k1/mcporigin/internal/registry"
	"github.com/k-k1/mcporigin/internal/registrydns"
)

const registryDNSFile = "data/registry-dns.json"

func runRegistryDNS(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("registry-dns", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync")
	statePath := fs.String("state", registryDNSFile, "previous observations, replaced after the run")
	max := fs.Int("max", 6000, "most namespace domains to query")
	budget := fs.Duration("budget", 5*time.Minute, "maximum time spent querying DNS")
	_ = fs.Parse(args)
	if *max < 0 || *budget <= 0 {
		return errors.New("registry-dns: max must be non-negative and budget must be positive")
	}
	var entries []registry.Entry
	if err := readJSON(*regPath, &entries); err != nil {
		return err
	}
	var previous registrydns.Observations
	if err := readJSON(*statePath, &previous); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "registry-dns: previous observations could not be read: %v\n", err)
		previous = nil
	}
	domains := registrydns.Domains(entries)
	lookupCtx, cancel := context.WithTimeout(ctx, *budget)
	defer cancel()
	observations := registrydns.Observe(lookupCtx, domains, previous, *max, net.DefaultResolver.LookupTXT)
	if err := ctx.Err(); err != nil {
		return err
	}
	c := observations.Count(domains, time.Now().UTC())
	fmt.Fprintf(os.Stderr, "registry-dns: %d domains, %d with keys, %d without, %d DNS errors, %d without a recent observation\n",
		len(domains), c.Published, c.Absent, c.Errors, c.NotChecked)
	return writeJSON(*statePath, observations)
}
