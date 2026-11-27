package lock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/google/uuid"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	lockFilePerm      = 0o640
	defaultTTL        = 5 * time.Minute
	flockPollInterval = 25 * time.Millisecond
)

var (
	// ErrExternalLock indicates an external desktop editor (e.g. MondoWrite) holds a lock.
	ErrExternalLock = errors.New("lock: external editor lock detected")
	// ErrLeased indicates another agent currently holds an active resource lease.
	ErrLeased = errors.New("lock: resource is leased by another owner")
	// ErrConflict indicates concurrent overlapping modifications could not be 3-way merged.
	ErrConflict = errors.New("lock: concurrent modification conflict")
)

// Lease represents an exclusive cooperative lock on a logical resource.
type Lease struct {
	Resource  string    `json:"resource"`
	Owner     string    `json:"owner"`
	Token     string    `json:"token"`
	Acquired  time.Time `json:"acquired"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Conflict describes a single paragraph-level merge conflict.
type Conflict struct {
	ParagraphIndex int    `json:"paragraphIndex"`
	Base           string `json:"base"`
	Current        string `json:"current"`
	Incoming       string `json:"incoming"`
}

// Manager coordinates file locks, cooperative leases, and optimistic merges.
type Manager struct {
	projectRoot string
	locksDir    string
	leasesPath  string
}

// NewManager creates a lock manager for a novel project directory.
func NewManager(projectRoot string) *Manager {
	locksDir := filepath.Join(projectRoot, ".novel", "locks")
	return &Manager{
		projectRoot: projectRoot,
		locksDir:    locksDir,
		leasesPath:  filepath.Join(locksDir, "leases.json"),
	}
}

// CheckExternalLocks checks whether MondoWrite (verrous/) or an external lock marker is active.
func (m *Manager) CheckExternalLocks() ([]string, error) {
	var found []string
	verrousDir := filepath.Join(m.projectRoot, "verrous")
	if entries, err := os.ReadDir(verrousDir); err == nil {
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), ".") {
				found = append(found, "verrous/"+e.Name())
			}
		}
	}
	extMarker := filepath.Join(m.locksDir, "external.lock")
	if _, err := os.Stat(extMarker); err == nil {
		found = append(found, "external.lock")
	}
	if len(found) > 0 {
		return found, fmt.Errorf("%w: %s", ErrExternalLock, strings.Join(found, ", "))
	}
	return nil, nil
}

// WithLock acquires an OS-level advisory flock for resource and invokes fn.
func (m *Manager) WithLock(ctx context.Context, resource string, fn func() error) error {
	if err := os.MkdirAll(m.locksDir, 0o750); err != nil {
		return fmt.Errorf("lock: mkdir locks: %w", err)
	}
	safe := strings.NewReplacer("/", "_", ":", "_", "\\", "_").Replace(resource)
	fl := flock.New(filepath.Join(m.locksDir, safe+".flock"))

	locked, err := fl.TryLockContext(ctx, flockPollInterval)
	if err != nil {
		return fmt.Errorf("lock: acquire flock %q: %w", resource, err)
	}
	if !locked {
		return fmt.Errorf("lock: timeout acquiring flock %q", resource)
	}
	defer func() {
		_ = fl.Unlock()
	}()
	return fn()
}

// AcquireLease reserves a resource for owner for ttl, returning a lease token.
func (m *Manager) AcquireLease(ctx context.Context, resource, owner string, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if owner == "" {
		owner = "anonymous"
	}
	var out Lease
	err := m.WithLock(ctx, "leases", func() error {
		leases, err := m.loadLeasesLocked()
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if existing, ok := leases[resource]; ok && existing.ExpiresAt.After(now) && existing.Owner != owner {
			return fmt.Errorf(
				"%w: %s held by %s until %s",
				ErrLeased,
				resource,
				existing.Owner,
				existing.ExpiresAt.Format(time.RFC3339),
			)
		}
		out = Lease{
			Resource:  resource,
			Owner:     owner,
			Token:     uuid.NewString(),
			Acquired:  now,
			ExpiresAt: now.Add(ttl),
		}
		leases[resource] = out
		return m.saveLeasesLocked(leases)
	})
	return out, err
}

// ReleaseLease releases a held lease if the token (or owner) matches.
func (m *Manager) ReleaseLease(ctx context.Context, resource, token string) error {
	return m.WithLock(ctx, "leases", func() error {
		leases, err := m.loadLeasesLocked()
		if err != nil {
			return err
		}
		existing, ok := leases[resource]
		if !ok {
			return nil
		}
		if token != "" && existing.Token != token && existing.Owner != token {
			return fmt.Errorf("%w: token mismatch for %s", ErrLeased, resource)
		}
		delete(leases, resource)
		return m.saveLeasesLocked(leases)
	})
}

// VerifyLease ensures resource is not leased by another owner.
func (m *Manager) VerifyLease(ctx context.Context, resource, ownerOrToken string) error {
	return m.WithLock(ctx, "leases", func() error {
		leases, err := m.loadLeasesLocked()
		if err != nil {
			return err
		}
		existing, ok := leases[resource]
		if !ok {
			return nil
		}
		if existing.ExpiresAt.Before(time.Now().UTC()) {
			delete(leases, resource)
			return m.saveLeasesLocked(leases)
		}
		if ownerOrToken != "" && (existing.Owner == ownerOrToken || existing.Token == ownerOrToken) {
			return nil
		}
		return fmt.Errorf("%w: %s held by %s", ErrLeased, resource, existing.Owner)
	})
}

// ListLeases returns all currently non-expired leases.
func (m *Manager) ListLeases(ctx context.Context) ([]Lease, error) {
	var active []Lease
	err := m.WithLock(ctx, "leases", func() error {
		leases, err := m.loadLeasesLocked()
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		changed := false
		for k, l := range leases {
			if l.ExpiresAt.Before(now) {
				delete(leases, k)
				changed = true
				continue
			}
			active = append(active, l)
		}
		if changed {
			return m.saveLeasesLocked(leases)
		}
		return nil
	})
	return active, err
}

// MergeOrVerify checks expectedHash against currentHTML. If they differ and
// baseHTML is provided, it attempts a paragraph-level 3-way merge across scenes.
func MergeOrVerify(chapterID, baseHTML, currentHTML, incomingHTML, expectedHash string) (string, []Conflict, error) {
	if expectedHash == "" || storage.ContentHash([]byte(currentHTML)) == expectedHash {
		return incomingHTML, nil, nil
	}
	if baseHTML == "" {
		return "", nil, fmt.Errorf("%w: chapter %s modified concurrently (expected hash %s, current %s)",
			ErrConflict, chapterID, expectedHash, storage.ContentHash([]byte(currentHTML)))
	}

	baseScenes, err1 := storage.ParseNEOHTML(chapterID, 1, baseHTML)
	currScenes, err2 := storage.ParseNEOHTML(chapterID, 1, currentHTML)
	incScenes, err3 := storage.ParseNEOHTML(chapterID, 1, incomingHTML)
	if err1 != nil || err2 != nil || err3 != nil || len(baseScenes) != len(currScenes) ||
		len(baseScenes) != len(incScenes) {
		return "", nil, fmt.Errorf(
			"%w: chapter %s structural divergence prevents automatic merge",
			ErrConflict,
			chapterID,
		)
	}

	mergedScenes := make([]core.Scene, len(baseScenes))
	var conflicts []Conflict

	for sIdx := range baseScenes {
		bParas := baseScenes[sIdx].Paragraphs
		cParas := currScenes[sIdx].Paragraphs
		iParas := incScenes[sIdx].Paragraphs
		if len(bParas) != len(cParas) || len(bParas) != len(iParas) {
			return "", nil, fmt.Errorf(
				"%w: scene %d paragraph count changed concurrently, manual merge required",
				ErrConflict,
				sIdx+1,
			)
		}
		mergedParas := make([]core.Paragraph, len(bParas))
		for pIdx := range bParas {
			bH := bParas[pIdx].HTML
			cH := cParas[pIdx].HTML
			iH := iParas[pIdx].HTML
			switch {
			case cH == iH:
				mergedParas[pIdx] = cParas[pIdx]
			case cH == bH:
				mergedParas[pIdx] = iParas[pIdx]
			case iH == bH:
				mergedParas[pIdx] = cParas[pIdx]
			default:
				conflicts = append(conflicts, Conflict{
					ParagraphIndex: pIdx,
					Base:           bParas[pIdx].PlainText,
					Current:        cParas[pIdx].PlainText,
					Incoming:       iParas[pIdx].PlainText,
				})
			}
		}
		mergedScenes[sIdx] = baseScenes[sIdx]
		mergedScenes[sIdx].Paragraphs = mergedParas
	}

	if len(conflicts) > 0 {
		return "", conflicts, fmt.Errorf("%w: %d paragraph conflict(s) in %s", ErrConflict, len(conflicts), chapterID)
	}
	return storage.RenderNEOHTML(mergedScenes), nil, nil
}

func (m *Manager) loadLeasesLocked() (map[string]Lease, error) {
	data, err := os.ReadFile(m.leasesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Lease{}, nil
		}
		return nil, fmt.Errorf("lock: read leases: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]Lease{}, nil
	}
	var leases map[string]Lease
	if err := json.Unmarshal(data, &leases); err != nil {
		return nil, fmt.Errorf("lock: parse leases: %w", err)
	}
	if leases == nil {
		leases = map[string]Lease{}
	}
	return leases, nil
}

func (m *Manager) saveLeasesLocked(leases map[string]Lease) error {
	data, err := json.MarshalIndent(leases, "", "  ")
	if err != nil {
		return fmt.Errorf("lock: marshal leases: %w", err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(m.leasesPath, data, lockFilePerm)
}
