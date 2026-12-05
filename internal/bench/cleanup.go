package bench

import (
	"strings"
)

type CleanupBundle struct {
	PS1   string   `json:"ps1"`
	SH    string   `json:"sh"`
	TXT   string   `json:"txt"`
	Paths []string `json:"paths"`
}

func (a *App) CleanupScripts() (CleanupBundle, error) {
	paths, err := a.DB.RejectedPaths()
	if err != nil {
		return CleanupBundle{}, err
	}
	if paths == nil {
		paths = []string{}
	}
	return CleanupBundle{PS1: ps1Script(paths), SH: shScript(paths), TXT: strings.Join(paths, "\n") + trailingNL(paths), Paths: paths}, nil
}

func trailingNL(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return "\n"
}

func psQuote(p string) string {
	return "'" + strings.ReplaceAll(p, "'", "''") + "'"
}

func shQuote(p string) string {
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

func ps1Script(paths []string) string {
	var b strings.Builder
	b.WriteString("# 抽卡回看台废片清理\n")
	b.WriteString("# 只送进回收站，不会永久删除。回看台本身不执行这个脚本。\n")
	b.WriteString("Add-Type -AssemblyName Microsoft.VisualBasic\n")
	b.WriteString("$paths = @(\n")
	for _, p := range paths {
		b.WriteString("  " + psQuote(p) + "\n")
	}
	b.WriteString(")\n")
	b.WriteString("foreach ($p in $paths) {\n")
	b.WriteString("  if (Test-Path -LiteralPath $p) {\n")
	b.WriteString("    [Microsoft.VisualBasic.FileIO.FileSystem]::DeleteFile($p, 'OnlyErrorDialogs', 'SendToRecycleBin')\n")
	b.WriteString("  } else {\n")
	b.WriteString("    Write-Output \"不在: $p\"\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}

func shScript(paths []string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("# 抽卡回看台废片清理。不使用 rm。回看台本身不执行这个脚本。\n")
	b.WriteString("set -eu\n")
	b.WriteString("trash_one() {\n")
	b.WriteString("  if command -v gio >/dev/null 2>&1; then gio trash \"$1\"; return; fi\n")
	b.WriteString("  if command -v trash-put >/dev/null 2>&1; then trash-put \"$1\"; return; fi\n")
	b.WriteString("  dir=\"${HOME}/.local/share/Trash/files\"\n")
	b.WriteString("  mkdir -p \"$dir\"\n")
	b.WriteString("  mv -- \"$1\" \"$dir/\"\n")
	b.WriteString("}\n")
	for _, p := range paths {
		b.WriteString("if [ -e " + shQuote(p) + " ]; then trash_one " + shQuote(p) + "; else echo \"不在: \" " + shQuote(p) + "; fi\n")
	}
	return b.String()
}
