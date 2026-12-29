# edgemap

![Multi-AZ Terraform architecture](docs/examples/multi-az.svg)

Read Terraform/OpenTofu configuration and produce a grouped architecture diagram
without cloud credentials, `terraform init`, or executing Terraform.

## Install

The current release is the candidate
[v0.1.0-rc.2](https://github.com/Infraedgecloud-tools/edgemap/releases/tag/v0.1.0-rc.2).
Download the archive for your platform from that page and check it against
`checksums.txt`, or build it with Go 1.27:

```sh
go install github.com/Infraedgecloud-tools/edgemap/cmd/edgemap@v0.1.0-rc.2
edgemap render path/to/terraform
```

From a checkout, `go install ./cmd/edgemap` builds the current source.

The default writes `diagram.svg` and editable `diagram.d2`. SVG icons are bundled
into data URIs; a generated SVG can be viewed offline. The D2 file refers to icons
by their public `https://icons.terrastruct.com` URLs, never by local cache paths.

## Commands

```sh
edgemap render [dir]
edgemap inspect [dir]
edgemap impact [dir] --plan plan.json
edgemap version
```

Flags of `render`:

| Flag | Default | Purpose |
| --- | --- | --- |
| `--plan` | unset | Local JSON plan for counts and change colours |
| `--out` | `diagram.svg` | Output path; extension must match format |
| `--format` | `svg` | `svg` (plus D2 sidecar) or `d2` only |
| `--layout` | `elk` | `elk` or `dagre` |
| `--no-icons` | false | Completely disable icon fetching (also on `impact`) |
| `--show-iam` | false | Draw IAM resources instead of badges |
| `--show-data` | false | Draw data sources |
| `--show-sg` | false | Draw security groups and rules instead of badges |
| `--direction` | `auto` | `down`, `right`, or whichever of the two is easier to read |
| `--show-wiring` | false | Draw attachments, rules and settings instead of folding them into their owner |
| `--show-repeats` | false | Draw identical regions and interchangeable siblings one by one |
| `--show-disabled` | false | Draw resources whose `count` or `for_each` makes none |
| `--var-file` | unset | Variable file to apply, as `terraform plan -var-file` (repeatable; also on `inspect`) |
| `--title` | Terraform architecture | Diagram heading |

## How it decides what to draw

AWS containment uses resource attributes: region → VPC → public/private/unknown
subnet tier. Provider aliases supply regions. Nonliteral regions remain labelled
as expressions; accounts are never inferred. A default route to an internet
gateway, public-IP assignment, a Name tag or the resource name can identify a
public subnet. Names identify private subnets; no evidence means `subnets`.

Edgemap works out `count`, `for_each`, regions and names from variable defaults,
`terraform.tfvars`, `*.auto.tfvars`, `--var-file`, locals and module inputs.
Resources that this switches off are left out, and the command says how many.
Anything that depends on a resource, a data source or a variable with no value
stays unknown: `optional` for an on/off condition, `×?` for a number.

ALBs, RDS, ASGs and Lambda functions referring to several subnets sit at their
shared tier, or their VPC when tiers differ. So do modules that are given
subnets. IAM, S3, Route53 and CloudFront go in `Global`.

Wiring is folded into what it belongs to, and its arrows move with it: a load
balancer points at the target group its listener forwards to. The box says
`+n wiring`. Wiring that several resources share, that has no visible owner, or
that a plan is about to destroy is always drawn.

Regions that hold the same things are drawn once, labelled with how many there
are and with `*` in place of the region in names. Four or more resources that
differ only in name share a box that says how many are alike. A different
setting that shows, arrow or planned change keeps them apart.

A resource called `this` or `main` is labelled with the name of its module.

Arrows point **from the consumer to its dependency**. Repeated references are
bundled, and two resources that refer to each other share a double-headed
arrow. An arrow to a subnet is dropped when placement already says it. Nesting replaces child-to-parent edges. Provider blocks,
variables, locals, outputs and Terraform backend configuration are never drawn.
IAM and security groups are hidden by default and summarized as badges on their
consumers. Data sources are hidden, and so are published modules that only work
out names or address ranges, except that a `data "aws_vpc"` still draws as a VPC
container while it holds visible resources. Use the `--show-*` flags to reveal
them. A directory with nothing else in it, such as an IAM stack, shows them
anyway.

Local modules and already-installed modules are expanded. Other modules remain
collapsed. The standard AWS VPC module has synthetic public/private tiers so
its subnet outputs can place callers without downloading the module.

## What a change affects

`edgemap impact` lists what depends on a planned change, with the chain that
connects them, and can draw just that part. It knows, for example, that a policy
reaches a function through its attachment and role. `--change ADDRESS` asks the
same without a plan, and `--format json` is meant for other tools. See
[change impact](docs/impact.md) for the rules, the limits and the report format.

## Plan overlays

Use `render --plan /path/to/plan.json` with JSON from `terraform show -json`. Only
resource addresses, types and action lists are retained; before/after values
are skipped. Plans stay local and must never be committed or uploaded.

Instance keys collapse onto their configuration node. Badges show the count
after the plan and per-action totals; replacements count as both create and
destroy. Red (destroy) takes priority over amber (change), then green (create).
Resources absent from configuration appear under `Plan-only · placement unknown`.
Counts for unexpanded modules describe aggregate plan resources. Forget actions
use grey and explicitly say that infrastructure remains.

## Limits and network behaviour

- Static approximation, not a Terraform evaluator or a deployed-resource inventory.
- Variables come from the files only. `TF_VAR_` environment variables, `-var`
  arguments and HCP Terraform workspace variables are not read, so a value set
  there can switch on something the diagram leaves out. Use `--var-file`.
- Functions that read files, the clock or randomness are never run.
- Resource literals such as a hard-coded subnet ID cannot establish references.
- Provider-specific semantic grouping is AWS only; the catalog is deliberately small.
- Broken files produce warnings and partial results. `inspect` lists the warnings.
- Symlinked and special-file inputs are skipped. Individual input files are limited
  to 16 MiB, module nesting to 32 levels, expanded module calls to 10,000 and parsed
  nodes to 10,000; exceeding the load or node limit stops with an error.
- SVG drawings, `impact --svg` included, fetch a fixed set of AWS icons from
  `https://icons.terrastruct.com` and cache them under the user cache directory.
  Fetch failures use plain shapes with a warning; after the first network failure
  no further icons are requested. `--format d2`, `--no-icons` and `impact`
  without `--svg` make no requests.
- No telemetry, cloud API calls, module downloads, or Terraform subprocesses.

## Contributing

Use pull requests and Conventional Commits. Run:

```sh
go test ./...
go test ./internal/parse -run='^$' -fuzz=FuzzParse -fuzztime=30s
golangci-lint run
golangci-lint fmt --diff
```

Inspect changes before updating goldens with `UPDATE_GOLDEN=1 go test ./...`.
Never commit Terraform plans, state, credentials or customer configuration.

Apache-2.0. Dependencies retain their own licences; third-party notices accompany
release archives. AWS icons are fetched separately and are not vendored here.


## Improving the diagrams

`go run ./internal/scorecard` renders 22 pinned public projects and scores how
readable each diagram is. CI fails if a score drops. See
[the quality loop](docs/quality-loop.md).

## Release and Action setup

Homebrew installs start with v0.1.0; the candidate is not in the tap. Once v0.1.0
is published, the command is:

```sh
brew install Infraedgecloud-tools/tap/edgemap
```

The composite Action downloads an exact release and checks the archive against that
release's `checksums.txt`. This detects a corrupted download, not a tampered release.
Use it after `actions/checkout`, with `contents: read`. Until v0.1.0 exists, pass
the candidate explicitly:

```yaml
- uses: Infraedgecloud-tools/edgemap@v0.1.0-rc.2
  with:
    directory: ./infrastructure
    version: v0.1.0-rc.2
```

On Windows runners, use `Infraedgecloud-tools/edgemap@main` with the same `version`
for now: the Action at that tag needs `unzip`, which GitHub's Windows image no longer has.

Pin the Action to the release commit SHA in production workflows. It uploads only
the SVG and adds a download link to the job summary; it does not post PR comments
or upload plans. GitHub artifact links are not inline SVG previews.

See [architecture](docs/architecture.md), [source adapters](docs/adding-a-source.md)
and [release gates](docs/releasing.md).

Built and maintained by [InfraEdge](https://infraedge.org).
