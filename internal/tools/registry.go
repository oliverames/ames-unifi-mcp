package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/oliverames/ames-unifi-mcp/internal/errorreport"
	"github.com/oliverames/ames-unifi-mcp/internal/permissions"
	"github.com/oliverames/ames-unifi-mcp/internal/version"
)

type Registry struct {
	mu          sync.RWMutex
	tools       map[string]Tool
	index       []ToolMeta
	permChecker *permissions.Checker
	version     version.Info
}

func NewRegistry(permChecker *permissions.Checker, ver version.Info) *Registry {
	return &Registry{
		tools:       make(map[string]Tool),
		permChecker: permChecker,
		version:     ver,
	}
}

func (r *Registry) Register(t Tool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if minVer := t.MinVersion(); minVer != "" {
		required, err := version.Parse(minVer)
		if err == nil && !r.version.AtLeast(required.Major, required.Minor, required.Patch) {
			return nil
		}
	}

	if !r.permChecker.Allowed(t.Category(), t.Action()) {
		r.index = append(r.index, ToolMeta{
			Name:        t.Name(),
			Description: t.Description() + " [PERMISSION DENIED — requires higher permission profile]",
			Category:    t.Category(),
			Mutating:    t.IsMutating(),
			MinVersion:  t.MinVersion(),
		})
		return nil
	}

	if removed := removedInVersion(t); removed != "" {
		boundary, err := version.Parse(removed)
		if err != nil {
			return fmt.Errorf("%s: invalid removal version: %w", t.Name(), err)
		}
		if r.version.AtLeast(boundary.Major, boundary.Minor, boundary.Patch) {
			t = &unavailableTool{Tool: t, reason: fmt.Sprintf("%s is not available on UniFi Network >=%s (detected %d.%d.%d)", t.Name(), removed, r.version.Major, r.version.Minor, r.version.Patch), removed: removed}
		}
	}

	wrapped := WithConfirm(t)

	r.tools[wrapped.Name()] = wrapped
	r.index = append(r.index, MetaFromTool(wrapped))
	return nil
}

func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

func (r *Registry) Index(category string) []ToolMeta {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if category == "" {
		return r.index
	}

	var filtered []ToolMeta
	for _, m := range r.index {
		if strings.EqualFold(string(m.Category), category) {
			filtered = append(filtered, m)
		}
	}
	return filtered
}

func (r *Registry) All() map[string]Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]Tool, len(r.tools))
	for k, v := range r.tools {
		out[k] = v
	}
	return out
}

func (r *Registry) Execute(ctx context.Context, name string, input json.RawMessage) (data json.RawMessage, err error) {
	t, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("unknown tool: %s", name)
	}
	defer errorreport.RecoverTool(name, &err)
	return t.Execute(ctx, input)
}

func (r *Registry) Batch(ctx context.Context, calls []BatchCall) []BatchResult {
	results := make([]BatchResult, len(calls))
	var wg sync.WaitGroup

	for i, call := range calls {
		wg.Add(1)
		go func(idx int, c BatchCall) {
			defer wg.Done()
			data, err := r.Execute(ctx, c.Name, c.Input)
			results[idx] = BatchResult{
				Name: c.Name,
				Data: data,
			}
			if err != nil {
				results[idx].Error = err.Error()
			}
		}(i, call)
	}

	wg.Wait()
	return results
}

type BatchCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type BatchResult struct {
	Name  string          `json:"name"`
	Data  json.RawMessage `json:"data,omitempty"`
	Error string          `json:"error,omitempty"`
}

func removedInVersion(t Tool) string {
	if v, ok := t.(interface{ RemovedInVersion() string }); ok {
		return v.RemovedInVersion()
	}
	return ""
}

type unavailableTool struct {
	Tool
	reason  string
	removed string
}

func (t *unavailableTool) Execute(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, fmt.Errorf("%s", t.reason)
}
func (t *unavailableTool) Description() string {
	return t.Tool.Description() + " [UNAVAILABLE: " + t.reason + "]"
}
func (t *unavailableTool) RemovedInVersion() string { return t.removed }
