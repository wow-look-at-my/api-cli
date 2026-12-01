// <request cache=>: a stored body answers a request in place of a send.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// noCacheMode makes a request skip its stored body. The fresh body is still stored.
var noCacheMode bool

// responseCacheDir is where stored bodies live. A package var so a test can redirect it.
var responseCacheDir = func() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "api-cli", "responses"), nil
}

// cacheNow is the clock the cache reads. A package var so a test can move it.
var cacheNow = time.Now

// validateCache checks cache= at load time.
func validateCache(r *Request, where string) error {
	if r.Cache == "" {
		return nil
	}
	ttl, err := parseWatchLength(where+": cache=", r.Cache)
	if err != nil {
		return err
	}
	if ttl <= 0 {
		return fmt.Errorf("%s: cache=%q must be greater than zero; remove cache= to send every time", where, r.Cache)
	}
	if len(r.AllowStatus) > 0 {
		return fmt.Errorf("%s: cache= stores a successful answer, and allow-status= keeps an error status as an answer; remove one of them", where)
	}
	return nil
}

// cacheTTL is the parsed cache= of a request. validateCache already accepted it.
func cacheTTL(r *Request) time.Duration {
	ttl, _ := parseWatchLength("cache=", r.Cache)
	return ttl
}

// cacheKey names the stored body of one rendered request. The carrier, the
// method, the URL, the headers and the body all count, so a request with a
// different credential reads a different entry.
func cacheKey(carrier string, p *preparedRequest) string {
	h := sha256.New()
	for _, part := range []string{carrier, p.Method, p.URL, p.Body} {
		fmt.Fprintf(h, "%d:%s\n", len(part), part)
	}
	for _, header := range p.Headers {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(header.Name), header.Name, len(header.Value), header.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// cachedBody is the file form of a stored body: the text and the format that reads it.
type cachedBody struct {
	Format string `json:"format"`
	Text   string `json:"text"`
}

// readCache returns the stored body for key. An entry past its expiry is a miss.
// The modification time of the file is the expiry.
func readCache(key string) (runBody, bool) {
	dir, err := responseCacheDir()
	if err != nil {
		return runBody{}, false
	}
	path := filepath.Join(dir, key+".json")
	info, err := os.Stat(path)
	if err != nil || !info.ModTime().After(cacheNow()) {
		return runBody{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return runBody{}, false
	}
	var stored cachedBody
	if err := json.Unmarshal(raw, &stored); err != nil {
		return runBody{}, false
	}
	return runBody{text: stored.Text, format: stored.Format}, true
}

// writeCache stores a body under key until ttl from now, and removes every
// entry that is past its expiry. Only the user can read the file.
func writeCache(key string, body runBody, ttl time.Duration) error {
	dir, err := responseCacheDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	sweepCache(dir)
	raw, err := json.Marshal(cachedBody{Format: body.format, Text: body.text})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, key+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	expiry := cacheNow().Add(ttl)
	if err := os.Chtimes(tmp.Name(), expiry, expiry); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, key+".json"))
}

// sweepCache removes the entries in dir that are past their expiry.
func sweepCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	now := cacheNow()
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || info.IsDir() || info.ModTime().After(now) {
			continue
		}
		os.Remove(filepath.Join(dir, entry.Name()))
	}
}

// storeResponse writes a fresh body to the cache. A cache that cannot be
// written costs the next run a send and nothing else, so it is a warning.
func storeResponse(key string, body runBody, ttl time.Duration, errOut io.Writer) {
	if err := writeCache(key, body, ttl); err != nil {
		fmt.Fprintf(errOut, "warning: cache= could not store the response: %v\n", err)
		return
	}
	logVerbose("request: stored the response for %s", ttl)
}
