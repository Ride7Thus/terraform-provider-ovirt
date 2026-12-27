#!/bin/sh
# validate.sh terraform|tofu: init and validate every example with the provider from
# dist/mirror. Runs in a container, see "make test-examples".
set -eu
cd "$(dirname "$0")/.."
# examples/vm reads the public key of the user
HOME=$(mktemp -d)
export HOME TF_CLI_CONFIG_FILE="$HOME/cli.rc"
mkdir "$HOME/.ssh"
: > "$HOME/.ssh/id_rsa.pub"
cat > "$TF_CLI_CONFIG_FILE" <<RC
provider_installation {
  filesystem_mirror {
    path = "$PWD/dist/mirror"
  }
}
RC
"$1" version
for example in examples/*/; do
  echo "== $example"
  dir=$(mktemp -d)
  cp "$example"*.tf "$dir"
  "$1" -chdir="$dir" init -input=false -no-color > "$dir/init.log" 2>&1 || { cat "$dir/init.log"; exit 1; }
  "$1" -chdir="$dir" validate -no-color
done
