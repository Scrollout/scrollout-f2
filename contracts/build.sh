#!/usr/bin/env bash
# Generates the OpenAPI file of each contract: npm run build
set -euo pipefail

for contract in settings-api published-revisions message-settings; do
  tsp compile "${contract}.tsp" --warn-as-error --option "@typespec/openapi3.output-file=${contract}.openapi.yaml"
done
