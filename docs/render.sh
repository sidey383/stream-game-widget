#!/usr/bin/env bash
# Перерисовывает SVG из PlantUML и добавляет белую подложку (<rect>),
# т.к. CSS-фон из PlantUML игнорируется многими просмотрщиками.
set -euo pipefail
cd "$(dirname "$0")"
plantuml -tsvg -o . diagrams/*.puml
for f in diagrams/*.svg; do
  grep -q 'data-bg="white"' "$f" || sed -i -E 's#<defs/>#<defs/><rect data-bg="white" x="0" y="0" width="100%" height="100%" fill="\#FFFFFF"/>#' "$f"
done
