package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type connectedProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Nickname string `json:"nickname,omitempty"`
}

func registerProfile(s *mcp.Server) {
	t := tool("get_profile", "Return the current authenticated NBTCA profile and its stable opaque ID.")
	t.Meta["openai/profile"] = true
	t.InputSchema = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	t.OutputSchema = json.RawMessage(`{
   "$schema":"https://json-schema.org/draft/2020-12/schema",
   "type":"object",
   "properties":{
     "id":{"type":"string","minLength":1,"pattern":"\\S","description":"Stable opaque identifier of the connected account."},
     "name":{"type":"string"},
     "email":{"type":"string"},
     "nickname":{"type":"string"}
   },
   "required":["id"],
   "additionalProperties":false
 }`)
	mcp.AddTool(s, t, getProfile)
}

// Keep the namespace stable across token, role and account-link changes.
func profileID(issuer, subject string) string {
	digest := sha256.Sum256([]byte("nbtca/saturday/profile\x00" + issuer + "\x00" + subject))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func getProfile(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, connectedProfile, error) {
	info := auth.TokenInfoFromContext(ctx)
	if info == nil {
		return nil, connectedProfile{}, auth.ErrInvalidToken
	}
	account, ok := info.Extra["profile"].(connectedProfile)
	if !ok || account.ID == "" {
		return nil, connectedProfile{}, auth.ErrInvalidToken
	}
	return nil, account, nil
}
