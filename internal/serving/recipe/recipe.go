// Package recipe loads recipe files (spec §7), resolves `extends`, validates
// recipes, checks their fit to a host and turns one recipe plus overrides
// plus the host's GPUs into a Plan. It never prints.
package recipe

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opengfx1030/bernie/internal/support/paths"
	"github.com/opengfx1030/bernie/recipes"
)

// Statuses a recipe can have.
var Statuses = []string{"validated", "experimental", "reference"}

// Model is the model a recipe serves.
type Model struct {
	Source     string  `json:"source,omitempty"`
	ServedName string  `json:"served_name,omitempty"`
	Revision   string  `json:"revision,omitempty"`
	HFRepo     string  `json:"hf_repo,omitempty"`
	Format     string  `json:"format,omitempty"`
	MaxSeqLen  int     `json:"max_seq_len,omitempty"`
	DownloadGB float64 `json:"download_gb,omitempty"`
}

// Requires is what a recipe needs from the host.
type Requires struct {
	Arch     []string `json:"arch,omitempty"`
	GPUs     int      `json:"gpus,omitempty"`
	VRAMGiB  float64  `json:"vram_gib,omitempty"`
	RAMGiB   float64  `json:"ram_gib,omitempty"`
	ROCmMin  string   `json:"rocm_min,omitempty"`
	Topology string   `json:"topology,omitempty"`
	Engine   string   `json:"engine,omitempty"`
	// DownloadGB is the size of the model download in GB (10^9 bytes).
	DownloadGB float64 `json:"download_gb,omitempty"`
	// KVBytesPerToken is the KV cache of one token over all ranks, in bytes,
	// with the recipe's cache dtype (spec §7.8).
	KVBytesPerToken float64 `json:"kv_bytes_per_token,omitempty"`
}

// Input is a named value the operator gives with --set NAME=VALUE.
type Input struct {
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Path        bool   `json:"path,omitempty"`
	Default     string `json:"default,omitempty"`
}

// Container is the image a recipe runs in. A nil *Container means the
// recipe runs in host mode only.
type Container struct {
	Image            string `json:"image,omitempty"`
	Digest           string `json:"digest,omitempty"`
	TunableOpProfile string `json:"tunableop_profile,omitempty"`
	ShmSize          string `json:"shm_size,omitempty"`
	Pull             *bool  `json:"pull,omitempty"`
	// DeviceAccess is how the container gets the GPU: classic, cdi or
	// auto (the default, spec §8.2).
	DeviceAccess string `json:"device_access,omitempty"`
}

// Spec is the file schema of spec §7.2 (schema 1 and schema 2).
type Spec struct {
	Schema      int                    `json:"schema"`
	Extends     []string               `json:"extends,omitempty"`
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	Status      string                 `json:"status,omitempty"`
	Priority    int                    `json:"priority,omitempty"`
	Entrypoint  string                 `json:"entrypoint,omitempty"`
	Engine      string                 `json:"engine,omitempty"`
	EnginePin   *EnginePin             `json:"engine_pin,omitempty"`
	Command     []string               `json:"command,omitempty"`
	Tags        []string               `json:"tags,omitempty"`
	Model       Model                  `json:"model"`
	Hardware    *HardwareSpec          `json:"hardware,omitempty"`
	Requires    Requires               `json:"requires"`
	Runtime     *RuntimeSpec           `json:"runtime,omitempty"`
	Inputs      map[string]Input       `json:"inputs,omitempty"`
	Container   *Container             `json:"container,omitempty"`
	Variants    map[string]VariantSpec `json:"variants,omitempty"`
	Receipts    []Receipt              `json:"receipts,omitempty"`
	// Env values are strings, numbers, booleans, or nil (unset the variable).
	Env map[string]any `json:"env,omitempty"`
	// Args are vllm flags without "--": scalars, booleans, maps and lists.
	Args map[string]any `json:"args,omitempty"`
	// Why maps a setting path to one short reason.
	Why map[string]string `json:"why,omitempty"`
}

// Recipe is one loaded (or resolved) recipe.
type Recipe struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Fragment bool   `json:"fragment"`
	Spec

	doc map[string]any // the file's own document, used by Resolve
}

// LoadError is a recipe file that did not load or resolve.
type LoadError struct {
	Source string `json:"source"`
	Err    string `json:"error"`
}

// Set is every loaded recipe, by id, plus the files that failed.
type Set struct {
	Recipes map[string]*Recipe `json:"recipes"`
	Errors  []LoadError        `json:"errors"`
}

// Load reads recipes in spec §7.1 order: embedded built-ins (or only
// engines/*.yaml starters when a synced opengfx1030/recipes catalog is active
// and BERNIE_BUILTIN_RECIPES!=1), then SyncDir(), then <config>/recipes, then
// each directory of $BERNIE_RECIPES, then extra (directories or files).
// Directories are walked recursively. A later file with the same id replaces
// an earlier one, except inside one directory tree, where a duplicate id is an
// error naming both paths. Files that fail are collected in Set.Errors.
func Load(extra ...string) Set {
	s := Set{Recipes: map[string]*Recipe{}, Errors: []LoadError{}}
	if hasSyncedCatalog() && os.Getenv("BERNIE_BUILTIN_RECIPES") != "1" {
		s.loadFSFiltered(recipes.FS, "builtin:", func(p string) bool {
			return strings.HasPrefix(p, "engines/")
		})
		s.loadCommunityDir(SyncDir())
	} else {
		s.loadFS(recipes.FS, "builtin:")
		if dir := SyncDir(); isDir(filepath.Join(dir, "recipes")) {
			s.loadCommunityDir(dir)
		}
	}
	s.loadPath(filepath.Join(paths.Config(), "recipes"), true)
	for _, d := range filepath.SplitList(os.Getenv("BERNIE_RECIPES")) {
		if d != "" {
			s.loadPath(d, false)
		}
	}
	for _, p := range extra {
		s.loadPath(p, false)
	}
	return s
}

// layer is one root of recipe files (the embedded tree, a directory or one
// file). A recipe id is unique inside a layer; a later layer replaces an
// earlier one (spec §7.1).
type layer struct {
	s    *Set
	seen map[string]string // id -> source
}

func (s *Set) newLayer() *layer { return &layer{s: s, seen: map[string]string{}} }

// loadFS walks fsys recursively and loads every *.yaml file.
func (s *Set) loadFS(fsys fs.FS, prefix string) {
	s.loadFSFiltered(fsys, prefix, nil)
}

func (s *Set) loadFSFiltered(fsys fs.FS, prefix string, keep func(string) bool) {
	l := s.newLayer()
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: prefix + p, Err: err.Error()})
			return nil
		}
		if d.IsDir() || !isRecipeFile(p) || (keep != nil && !keep(p)) {
			return nil
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: prefix + p, Err: err.Error()})
			return nil
		}
		l.add(prefix+p, b)
		return nil
	})
}

// loadPath loads one file, or every *.yaml/*.yml file below a directory
// (recursively, in path order).
func (s *Set) loadPath(p string, optional bool) {
	st, err := os.Stat(p)
	if err != nil {
		if !optional {
			s.Errors = append(s.Errors, LoadError{Source: p, Err: err.Error()})
		}
		return
	}
	l := s.newLayer()
	if !st.IsDir() {
		l.addFile(p)
		return
	}
	_ = filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
		if err != nil {
			s.Errors = append(s.Errors, LoadError{Source: f, Err: err.Error()})
			return nil
		}
		if !d.IsDir() && isRecipeFile(f) {
			l.addFile(f)
		}
		return nil
	})
}

func isRecipeFile(p string) bool {
	e := filepath.Ext(p)
	return e == ".yaml" || e == ".yml"
}

func (l *layer) addFile(f string) {
	b, err := os.ReadFile(f)
	if err != nil {
		l.s.Errors = append(l.s.Errors, LoadError{Source: f, Err: err.Error()})
		return
	}
	l.add(f, b)
}

// add parses one file. A second file with an id already seen in this layer
// is an error naming both paths; the first file stays.
func (l *layer) add(source string, b []byte) {
	r, err := Parse(source, b)
	if err != nil {
		l.s.Errors = append(l.s.Errors, LoadError{Source: source, Err: err.Error()})
		return
	}
	if first, dup := l.seen[r.ID]; dup {
		l.s.Errors = append(l.s.Errors, LoadError{Source: source,
			Err: fmt.Sprintf("duplicate recipe id %q: also defined in %s", r.ID, first)})
		return
	}
	l.seen[r.ID] = source
	l.s.Recipes[r.ID] = r
}

// IDs returns the ids of the set, sorted. Fragments are included only when
// fragments is true.
func (s Set) IDs(fragments bool) []string {
	out := make([]string, 0, len(s.Recipes))
	for id, r := range s.Recipes {
		if r.Fragment && !fragments {
			continue
		}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
