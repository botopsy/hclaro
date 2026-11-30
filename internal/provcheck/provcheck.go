// Package provcheck looks up the newest stable version of provider sources on the public
// Terraform or OpenTofu registry (M36-04 Part B). It is opt-in (saved in providers.json), runs
// only on an explicit request, never under --strict-local, and sends nothing but the
// namespace/type of public provider sources. Results are returned, never stored.
package provcheck

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"

	"hclaro/internal/safefile"
)

const (
	prefsFile  = "providers.json"
	maxBody    = 2 << 20
	timeout    = 10 * time.Second
	concurrent = 4
	MaxSources = 200
)

// Registries are the public registry hosts by engine; tests point them at a fake server.
var Registries = map[string]string{"terraform": "https://registry.terraform.io", "opentofu": "https://registry.opentofu.org"}

var (
	source  = regexp.MustCompile(`^([a-z0-9.-]{1,100})/([a-z0-9][a-z0-9-]{0,63})/([a-z0-9][a-z0-9_-]{0,63})$`)
	stable  = regexp.MustCompile(`^(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)
	public  = map[string]bool{"registry.terraform.io": true, "registry.opentofu.org": true}
	errSend = errors.New("could not check")
)

// Result is one provider's outcome. Exactly one of Latest, Skipped and Error is set.
type Result struct {
	Source  string `json:"source"`
	Latest  string `json:"latest,omitempty"`
	Skipped string `json:"skipped,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Service holds the opt-in switch. A nil Service or Strict disables every route.
type Service struct {
	Strict bool
	Client *http.Client // nil means a client using the environment proxy and system roots

	mu      sync.Mutex
	enabled bool
	dir     string
}

// Enabled reports whether checks may run: opted in and not strict local-only.
func (s *Service) Enabled() bool {
	if s == nil || s.Strict {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

// UsePrefs loads the saved switch from dir (missing or unreadable means off) and saves later changes there.
func (s *Service) UsePrefs(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
	r, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer r.Close()
	f, err := r.Open(prefsFile)
	if err != nil {
		return
	}
	defer f.Close()
	var p struct{ Enabled bool }
	if json.NewDecoder(io.LimitReader(f, 4<<10)).Decode(&p) == nil {
		s.enabled = p.Enabled
	}
}

// SetEnabled changes and saves the switch. Turning it on under strict local-only mode is refused.
func (s *Service) SetEnabled(on bool) error {
	if s.Strict {
		return errors.New("provider version checks are off in strict local-only mode")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir != "" {
		b, _ := json.Marshal(struct {
			Enabled bool `json:"enabled"`
		}{on})
		if err := safefile.WriteAtomic(s.dir, prefsFile, ".providers-", b); err != nil {
			return errors.New("the setting could not be saved")
		}
	}
	s.enabled = on
	return nil
}

// Check looks up each valid source on the engine's registry: at most 4 at once, 10 s each.
// Sources that are not on a public registry are skipped with the reason and never sent.
func (s *Service) Check(ctx context.Context, engine string, sources []string) []Result {
	base := Registries[engine]
	client := s.Client
	if client == nil {
		client = &http.Client{}
	}
	out := make([]Result, len(sources))
	sem := make(chan struct{}, concurrent)
	var wg sync.WaitGroup
	for i, src := range sources {
		out[i].Source = src
		m := source.FindStringSubmatch(src)
		switch {
		case m == nil:
			out[i].Skipped = "Not checked: not a provider source"
		case !public[m[1]]:
			out[i].Skipped = "Not checked: private source"
		default:
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				v, err := latest(ctx, client, base+"/v1/providers/"+m[2]+"/"+m[3]+"/versions")
				if err != nil {
					out[i].Error = "Not checked: the registry did not answer"
				} else if v == "" {
					out[i].Error = "Not checked: no stable version listed"
				} else {
					out[i].Latest = v
				}
			}()
		}
	}
	wg.Wait()
	return out
}

func latest(ctx context.Context, c *http.Client, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", errSend
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(b) > maxBody {
		return "", errSend
	}
	var body struct {
		Versions []struct {
			Version string `json:"version"`
		} `json:"versions"`
	}
	if json.Unmarshal(b, &body) != nil {
		return "", errSend
	}
	best, bestKey := "", [3]int{-1}
	for _, v := range body.Versions {
		m := stable.FindStringSubmatch(v.Version) // prereleases and odd strings never match
		if m == nil {
			continue
		}
		var k [3]int
		for j := range k {
			k[j], _ = strconv.Atoi(m[j+1])
		}
		if k[0] > bestKey[0] || k[0] == bestKey[0] && (k[1] > bestKey[1] || k[1] == bestKey[1] && k[2] > bestKey[2]) {
			best, bestKey = v.Version, k
		}
	}
	return best, nil
}
