#!/usr/bin/env bash
# Render-check every Mermaid diagram under docs/. OS-agnostic (macOS + Ubuntu).
# Extracts each ```mermaid fenced block from every docs/**/*.md and renders it with
# mermaid-cli (mmdc) fetched on demand via npx; any block that fails to parse/render
# fails the script (exit 1). This is the CI render gate for R17.2 — no repo dependency,
# mmdc is never committed. Requires: bash, node/npm (npx). Chromium is fetched by mmdc.
set -euo pipefail

# Pin mmdc close to GitHub's mermaid version so the gate is representative of GitHub rendering.
MMDC_VERSION="11.4.2"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DOCS_DIR="$ROOT/docs"
PUPPETEER_CONFIG="$ROOT/scripts/puppeteer-config.json"

if [ ! -d "$DOCS_DIR" ]; then
  echo "No docs/ directory at $DOCS_DIR — nothing to render."
  exit 0
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

total=0
failed=0

# Iterate every markdown file under docs/.
while IFS= read -r md; do
  rel="${md#"$ROOT"/}"
  # Extract each fenced ```mermaid block individually into its own .mmd file.
  # awk keeps each output file open and APPENDS subsequent lines within the run,
  # so multiple blocks in one file are captured separately (block-1, block-2, ...).
  base="$(printf '%s' "$rel" | tr '/.' '__')"
  # Fence-open must match GitHub exactly: ```mermaid with no space before "mermaid".
  awk -v pre="$WORK/$base" '
    /^```mermaid[[:space:]]*$/ { inb=1; idx++; fn=pre".block-"idx".mmd"; next }
    inb && /^```[[:space:]]*$/ { inb=0; next }
    inb { print > fn }
  ' "$md"
done < <(find "$DOCS_DIR" -type f -name '*.md' | sort)

# Render every extracted block.
shopt -s nullglob
for mmd in "$WORK"/*.mmd; do
  total=$((total + 1))
  label="$(basename "$mmd")"
  if npx -y "@mermaid-js/mermaid-cli@${MMDC_VERSION}" \
        -p "$PUPPETEER_CONFIG" -i "$mmd" -o "$mmd.svg" >"$mmd.log" 2>&1; then
    echo "PASS  $label"
  else
    echo "FAIL  $label"
    sed 's/^/        /' "$mmd.log" | tail -n 15
    failed=$((failed + 1))
  fi
done
shopt -u nullglob

echo "----"
echo "Mermaid blocks: $total total, $failed failed."

# ---- Link check: every LOCAL link in every docs/**/*.md must resolve (R17.6) ----
# External URLs (http/https/mailto) and pure #anchor fragments are not files — skipped.
# Each link resolves relative to its OWN file's directory (or repo root as a fallback).
broken=0
while IFS= read -r doc; do
  docdir="$(dirname "$doc")"
  while IFS= read -r target; do
    case "$target" in
      http://*|https://*|mailto:*|\#*) continue ;;
    esac
    path="${target%%#*}"   # strip any #anchor suffix
    [ -z "$path" ] && continue
    if [ ! -e "$docdir/$path" ] && [ ! -e "$ROOT/$path" ]; then
      echo "BROKEN LINK  ${doc#"$ROOT"/} -> $target"
      broken=$((broken + 1))
    fi
  done < <(grep -oE '\]\(([^)]+)\)' "$doc" | sed -E 's/^\]\(//; s/\)$//')
done < <(find "$DOCS_DIR" -type f -name '*.md' | sort)
echo "docs/**/*.md links: $broken broken."

if [ "$failed" -gt 0 ] || [ "$broken" -gt 0 ]; then
  echo "Docs check FAILED."
  exit 1
fi

echo "Docs check passed."
