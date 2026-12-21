// Package plugins shares packaged assets with the MCP server.
package plugins

import _ "embed"

//go:embed nbtca/assets/icon.png
var NBTCAIcon []byte

//go:embed nbtca/skills/repairs/SKILL.md
var RepairsSkill string
