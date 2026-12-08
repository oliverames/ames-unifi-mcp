package core

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/oliverames/ames-unifi-mcp/internal/client"
	"github.com/oliverames/ames-unifi-mcp/internal/inputvalidation"
	"github.com/oliverames/ames-unifi-mcp/internal/permissions"
)

type HandlerFunc func(ctx context.Context, input json.RawMessage) (json.RawMessage, error)

type BaseTool struct {
	ToolName     string
	ToolDesc     string
	ToolCategory permissions.Category
	ToolAction   permissions.Action
	Schema       json.RawMessage
	Mutating     bool
	MinVer       string
	RemovedVer   string
	Undocumented bool
	Client       *client.Client
	Handler      HandlerFunc
}

func (b *BaseTool) Name() string                   { return b.ToolName }
func (b *BaseTool) Description() string            { return b.ToolDesc }
func (b *BaseTool) Category() permissions.Category { return b.ToolCategory }
func (b *BaseTool) Action() permissions.Action     { return b.ToolAction }
func (b *BaseTool) InputSchema() json.RawMessage   { return b.Schema }
func (b *BaseTool) IsMutating() bool               { return b.Mutating }
func (b *BaseTool) MinVersion() string             { return b.MinVer }
func (b *BaseTool) RemovedInVersion() string       { return b.RemovedVer }
func (b *BaseTool) IsUndocumented() bool           { return b.Undocumented }

func (b *BaseTool) Execute(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
	if err := inputvalidation.Validate(b.Schema, input); err != nil {
		return nil, fmt.Errorf("%s: %w", b.ToolName, err)
	}
	if b.Handler == nil {
		return nil, fmt.Errorf("no handler for tool %s", b.ToolName)
	}
	return b.Handler(ctx, input)
}

func noInputSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}

func macSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"mac": {
				"type": "string",
				"description": "Device MAC address (lowercase, colon-separated)"
			}
		},
		"required": ["mac"]
	}`)
}

func idSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"id": {
				"type": "string",
				"description": "The resource _id"
			}
		},
		"required": ["id"]
	}`)
}

func NoInputSchema() json.RawMessage { return noInputSchema() }

func MacSchema() json.RawMessage { return macSchema() }

func IDSchema() json.RawMessage { return idSchema() }
