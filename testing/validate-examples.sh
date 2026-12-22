#!/bin/sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
tool=${TF:-terraform}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

mirror="$work/mirror/registry.terraform.io/iamtelescope/telescope/1.0.0/$(go env GOOS)_$(go env GOARCH)"
mkdir -p "$mirror"
go -C "$root" build -ldflags "-X main.version=1.0.0" -o "$mirror/terraform-provider-telescope_v1.0.0" .

cat > "$work/terraformrc" <<RC
provider_installation {
  filesystem_mirror {
    path    = "$work/mirror"
    include = ["registry.terraform.io/iamtelescope/telescope"]
  }
  direct {
    exclude = ["registry.terraform.io/iamtelescope/telescope"]
  }
}
RC
export TF_CLI_CONFIG_FILE="$work/terraformrc"

failed=0
for file in $(find "$root/examples" -name '*.tf' | sort); do
  dir="$work/run"
  rm -rf "$dir"
  mkdir -p "$dir"
  cp "$file" "$dir/main.tf"
  if ! grep -q required_providers "$file"; then
    cat > "$dir/versions.tf" <<TF
terraform {
  required_providers {
    telescope = {
      source = "iamtelescope/telescope"
    }
  }
}
TF
  fi
  name=${file#"$root"/}
  touch "$dir/ca.pem"
  if ! "$tool" -chdir="$dir" init -backend=false -input=false -no-color > "$work/log" 2>&1; then
    echo "FAIL  $name"
    cat "$work/log"
    failed=1
    continue
  fi
  problems=$("$tool" -chdir="$dir" validate -json | jq -r '.diagnostics[] | select(.severity == "error" and .summary != "Reference to undeclared resource") | "      \(.summary): \(.detail)"')
  if [ -n "$problems" ]; then
    echo "FAIL  $name"
    echo "$problems"
    failed=1
  else
    echo "ok    $name"
  fi
done
exit $failed
