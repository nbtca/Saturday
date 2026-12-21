package mcpserver

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/nbtca/saturday/plugins"
	"gopkg.in/yaml.v3"
)

const repairSkillURI = "skill://nbtca/repairs/SKILL.md"

type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skillEntry struct {
	URI         string         `json:"uri"`
	Frontmatter map[string]any `json:"frontmatter"`
	Resources   []skillFile    `json:"resources"`
}

type skillResult struct {
	mcp.ResultBase
	mcp.Cacheable
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills,omitempty"`
	Skill      *skillEntry  `json:"skill,omitempty"`
}

type getSkillParams struct {
	mcp.ParamsBase
	URI string `json:"uri"`
}

func registerRepairSkill(s *mcp.Server) error {
	text := plugins.RepairsSkill
	header, _, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
	var fields map[string]any
	if !ok || yaml.Unmarshal([]byte(header), &fields) != nil || fields["name"] != "repairs" {
		return fmt.Errorf("invalid repairs skill frontmatter")
	}
	description, _ := fields["description"].(string)
	if description == "" {
		return fmt.Errorf("missing repairs skill description")
	}
	entry := skillEntry{URI: repairSkillURI, Frontmatter: fields, Resources: []skillFile{{
		URI: repairSkillURI, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))), Size: len(text),
	}}}
	cache := mcp.Cacheable{CacheScope: "private", TTLMs: 300000}
	s.AddResource(&mcp.Resource{URI: repairSkillURI, Name: "repairs", Description: description, MIMEType: "text/markdown"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Cacheable: cache, Contents: []*mcp.ResourceContents{{URI: repairSkillURI, MIMEType: "text/markdown", Text: text}}}, nil
		})
	if err := mcp.AddReceivingCustomMethod(s, "skills/list", func(context.Context, *mcp.ServerSession, *mcp.ParamsBase) (*skillResult, error) {
		return &skillResult{Cacheable: cache, ResultType: "complete", Skills: []skillEntry{entry}}, nil
	}); err != nil {
		return err
	}
	return mcp.AddReceivingCustomMethod(s, "skills/get", func(_ context.Context, _ *mcp.ServerSession, p *getSkillParams) (*skillResult, error) {
		if p == nil || p.URI != repairSkillURI {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "unknown skill URI"}
		}
		return &skillResult{Cacheable: cache, ResultType: "complete", Skill: &entry}, nil
	})
}
