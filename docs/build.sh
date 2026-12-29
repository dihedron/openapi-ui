#!/usr/bin/env bash
# Builds the openapi-ui Guide into build/docs/ (not dist/, which
# goreleaser cleans): an AsciiDoc book in docs/, set as a tagged PDF (PDF/UA-1) by aldvs, at a pinned version, in the oreilly theme of
# aldvs-themes, pinned by its SHA-256.
#
#   docs/build.sh
#
# DOCS_VERSION sets the version printed in the guide (default: git
# describe). Needs Go, curl and sha256sum: aldvs is installed into
# build/tools, and the theme pack is downloaded into build/themes.
set -euo pipefail

readonly ALDVS_VERSION=v0.21.0
readonly THEME=oreilly THEME_VERSION=1.1.2
readonly THEME_SHA256=f070de28a8feb5e0f88d2aa794c18e02ac6852fc16614b69421456d73866b78e
readonly THEME_URL="https://raw.githubusercontent.com/dihedron/aldvs-themes/main/themes/$THEME-$THEME_VERSION.zip"

die() {
	echo "docs: $*" >&2
	exit 1
}

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo"

version="${DOCS_VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
version="${version#v}"
date="$(date -u +%Y-%m-%d)"

tools="$repo/build/tools"
aldvs="$tools/aldvs-$ALDVS_VERSION"
if [[ ! -x "$aldvs" ]]; then
	echo "docs: installing aldvs $ALDVS_VERSION"
	GOBIN="$tools" go install "github.com/dihedron/aldvs/cmd/aldvs@$ALDVS_VERSION"
	mv "$tools/aldvs" "$aldvs"
fi

# the pack is checked by its pinned hash, so no index on the network is trusted
themes="$repo/build/themes"
pack="$themes/$THEME-$THEME_VERSION.zip"
mkdir -p "$themes"
if [[ ! -f "$pack" ]] || ! sha256sum --status -c <<<"$THEME_SHA256  $pack"; then
	echo "docs: downloading the theme $THEME $THEME_VERSION"
	curl -fsSL --retry 5 --proto '=https' -o "$pack.part" "$THEME_URL"
	mv "$pack.part" "$pack"
fi
sha256sum --quiet -c <<<"$THEME_SHA256  $pack" || die "$pack: not the pinned theme (sha256 $THEME_SHA256)"

out=build/docs
mkdir -p "$out"
pdf="$out/openapi-ui-guide-$version.pdf"
echo "docs: $pdf"
"$aldvs" document compile -q -f pdf -O pdfua=1 --theme-dir "$themes" --theme "$THEME@$THEME_VERSION" \
	-a revnumber="$version" -a revdate="$date" -o "$pdf" docs/guide.adoc
