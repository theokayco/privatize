// Command copydata copies the offline snapshot and the SDK map from the lists build (lists/dist) into
// internal/data, where they are embedded in the binary, and writes snapshot-meta.json so `privatize version`
// can answer without opening the whole snapshot. Run it with `go generate ./internal/data` or `make data`.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	from := flag.String("from", "../../../lists/dist", "the lists build folder (holds snapshot/ and sdks.json)")
	to := flag.String("to", ".", "where to write")
	flag.Parse()
	if err := run(*from, *to); err != nil {
		fmt.Fprintln(os.Stderr, "copydata:", err)
		os.Exit(1)
	}
}

func run(from, to string) error {
	gz, err := os.ReadFile(filepath.Join(from, "snapshot", "privatize-snapshot.json.gz"))
	if err != nil {
		return err
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	var snap struct {
		Format      int                 `json:"format"`
		ListVersion string              `json:"list_version"`
		MapVersion  string              `json:"map_version"`
		UpdatedAt   string              `json:"updated_at"`
		Sources     json.RawMessage     `json:"sources"`
		License     string              `json:"license"`
		Companies   []json.RawMessage   `json:"companies"`
		Lists       map[string][]string `json:"lists"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("snapshot doesn't parse: %w", err)
	}
	if snap.ListVersion == "" || len(snap.Companies) == 0 || len(snap.Lists) == 0 {
		return fmt.Errorf("snapshot is missing list_version, companies or lists")
	}
	sdks, err := os.ReadFile(filepath.Join(from, "sdks.json"))
	if err != nil {
		return err
	}
	var s struct {
		SDKs []json.RawMessage `json:"sdks"`
	}
	if err := json.Unmarshal(sdks, &s); err != nil || len(s.SDKs) == 0 {
		return fmt.Errorf("sdks.json doesn't parse or is empty")
	}
	sizes := map[string]int{}
	for k, v := range snap.Lists {
		sizes[k] = len(v)
	}
	meta, _ := json.MarshalIndent(map[string]any{
		"format": snap.Format, "list_version": snap.ListVersion, "map_version": snap.MapVersion,
		"updated_at": snap.UpdatedAt, "sources": snap.Sources, "license": snap.License,
		"companies": len(snap.Companies), "sdks": len(s.SDKs), "list_sizes": sizes,
	}, "", "  ")
	for name, b := range map[string][]byte{"privatize-snapshot.json.gz": gz, "sdks.json": sdks, "snapshot-meta.json": append(meta, '\n')} {
		if err := os.WriteFile(filepath.Join(to, name), b, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("copied list %s (updated %s): %d companies, %d SDKs\n", snap.ListVersion, snap.UpdatedAt, len(snap.Companies), len(s.SDKs))
	return nil
}
