# List the recipes.
default:
    @just --list

# Regenerate the API types from the Go OpenAPI document.
types:
    pnpm --dir web gen

# Run every check that needs no browser: vet, gofmt, a tidy go.mod, the Go
# tests with the race detector, the frontend checks and build, and the manual.
check: fmt-check
    go vet ./...
    go mod tidy -diff
    go test -race ./...
    pnpm --dir web check
    pnpm --dir web test
    pnpm --dir web build
    pnpm --dir docs build

# Fail when a Go file is not gofmt'd, and print the files.
fmt-check:
    #!/bin/sh
    files=$(gofmt -l $(git ls-files '*.go'))
    if [ -n "$files" ]; then
        echo "not gofmt'd:"
        echo "$files"
        exit 1
    fi

# Build the user CLI: no UI, no database, no build tags.
build-cli:
    go build -o tstamps ./cmd/tstamps

# Build the server binary with the UI and the manual embedded.
build: types
    pnpm --dir web build
    pnpm --dir docs build
    go build -tags web -o tstamps-server ./cmd/tstamps-server

# Build a static, stripped server binary for deployment (the SQLite driver is pure Go, so no CGO).
# Pass os and arch to cross-compile, for example `just build-prod linux arm64`.
build-prod os="" arch="": types
    pnpm --dir web build
    pnpm --dir docs build
    CGO_ENABLED=0 GOOS={{os}} GOARCH={{arch}} go build -tags web -trimpath -ldflags='-s -w' -o tstamps-server ./cmd/tstamps-server

# Build locally and deploy with Ansible: just deploy time.example.com [user] [arch]
deploy host user="" arch="amd64":
    just build-prod linux {{arch}}
    ansible-playbook -i "{{host}},"{{ if user == "" { "" } else { " -u " + quote(user) } }} deploy/ansible/deploy.yml

# Build locally and deploy the public demo: just deploy-demo demo.example.com [user] [arch]
deploy-demo host user="" arch="amd64":
    just build-prod linux {{arch}}
    ansible-playbook -K -i "{{host}},"{{ if user == "" { "" } else { " -u " + quote(user) } }} deploy/ansible/deploy-demo.yml

# Provision a fresh Debian/Ubuntu VM as root with Ansible: just provision example.com [domain] [admin-email]. The domain must already resolve to the host.
provision host domain="" email="" arch="amd64":
    just build-prod linux {{arch}}
    ansible-playbook -i "{{host}}," -u root deploy/ansible/provision.yml -e tstamps_domain={{ if domain == "" { host } else { domain } }} -e tstamps_admin_email={{email}}

# Provision the public demo on a VM: just provision-demo demo.example.com [domain]. Same playbook, demo site only; run it on a production VM to add the demo beside it.
provision-demo host domain="" arch="amd64":
    just build-prod linux {{arch}}
    ansible-playbook -i "{{host}}," -u root deploy/ansible/provision.yml -e tstamps_prod=false -e tstamps_demo=true -e tstamps_domain={{host}} -e tstamps_demo_domain={{ if domain == "" { host } else { domain } }}

# Build the manual into web/dist/docs; a dead internal link fails the build.
docs:
    pnpm --dir docs build

# Preview the manual at http://localhost:5174/docs/ with hot reload.
docs-dev:
    pnpm --dir docs dev

# Run the API and the Vite dev server together, both reloading (needs hivemind and air).
# Port: `just dev 8081` puts the API on 8081 and the UI proxies to it. Default 8080, or TSTAMPS_ADDR when set.
dev port=env("TSTAMPS_ADDR", "8080"): types
    @addr="{{port}}"; case "$addr" in *:*) ;; *) addr=":$addr" ;; esac; \
        TSTAMPS_ADDR="$addr" hivemind Procfile.dev

# Same as `just dev`, with the seeded demo workspace in ./demo.db.
dev-demo port=env("TSTAMPS_ADDR", "8080"):
    TSTAMPS_DEMO=true TSTAMPS_DB=./demo.db just dev {{port}}

# Run the API with hot reload; the UI is served by `pnpm --dir web dev`.
serve-watch:
    air

# Run the server binary with the UI and the manual embedded.
# Port: PORT=8081 just serve (default 8080).
serve *args:
    @if [ ! -f ./tstamps-server ]; then just build; fi
    ./tstamps-server serve --addr :${PORT:-8080} {{args}}

# Create a workspace (slug, admin email, admin name) and print its initial password.
workspace-create slug email name:
    go run ./cmd/tstamps-server workspace create {{slug}} --db ./tstamps.db --email {{email}} --name "{{name}}"

# Run the browser smoke test against a freshly built server, and leave one
# screenshot per screen in web/test-results/shots/.
e2e: build
    pnpm --dir web exec playwright install chromium
    pnpm --dir web e2e
    @echo "screenshots: web/test-results/shots/"
