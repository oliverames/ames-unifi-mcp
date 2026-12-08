package tools

import (
	"context"
	"encoding/json"

	"github.com/oliverames/ames-unifi-mcp/internal/permissions"
)

type Tool interface {
	Name() string

	Description() string

	Category() permissions.Category

	Action() permissions.Action

	InputSchema() json.RawMessage

	Execute(ctx context.Context, input json.RawMessage) (json.RawMessage, error)

	IsMutating() bool

	MinVersion() string

	IsUndocumented() bool
}

type ToolMeta struct {
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Category     permissions.Category `json:"category"`
	Mutating     bool                 `json:"mutating"`
	MinVersion   string               `json:"min_version,omitempty"`
	RemovedIn    string               `json:"removed_in,omitempty"`
	Undocumented bool                 `json:"undocumented,omitempty"`
}

func MetaFromTool(t Tool) ToolMeta {
	return ToolMeta{
		Name:         t.Name(),
		Description:  t.Description(),
		Category:     t.Category(),
		Mutating:     t.IsMutating(),
		MinVersion:   t.MinVersion(),
		RemovedIn:    removedInVersion(t),
		Undocumented: t.IsUndocumented(),
	}
}
