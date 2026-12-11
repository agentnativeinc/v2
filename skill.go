// Package v2 embeds shared plugin assets used by the v2 CLI.
package v2

import _ "embed"

// SkillMD is the shared v2 agent skill installed by `v2 setup`.
//
//go:embed plugin/skills/v2/SKILL.md
var SkillMD string
