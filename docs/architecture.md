# Architecture

Edgemap describes declared infrastructure from local files. It does not run Terraform, initialise modules, call cloud APIs or verify deployed state. A diagram is a static approximation: unresolved expressions remain unresolved, and references are not evidence that network traffic flows between two resources.

## Boundaries

| Package | Responsibility |
| --- | --- |
| `internal/source` | Adapter contract, declaration types and bounded regular-file reads |
| `internal/parse` | Terraform HCL/JSON declarations, literal values, expression references and diagnostics |
| `internal/graph` | Scoped addresses, module inputs/outputs, provider regions, containment and reference edges |
| `internal/catalog` | AWS service metadata and attributes that establish containment |
| `internal/eval` | Static evaluation of variables, locals and pure functions |
| `internal/scorecard` | Development tool that scores diagrams of pinned public projects |
| `internal/plan` | Metadata-only plan decoding, instance counts and action annotations |
| `internal/impact` | What a planned or supposed change reaches, and the report of it |
| `internal/filter` | Display-only IAM/data/security-group filtering and badges |
| `internal/render` | Deterministic D2 emission, layouts, SVG and icon handling |

The pipeline builds the full graph, applies optional plan metadata, filters display noise, then renders. Filtering copies the graph; it does not change source discovery or the graph used by `inspect`.

## Parsing and resolution

`Source.Load(ctx, dir)` reads one directory. The Terraform adapter accepts `.tf`, `.tf.json`, `.tofu` and `.tofu.json`, lets a `.tofu` file replace the `.tf` file of the same name as OpenTofu does, and merges `override` files argument by argument; the graph builder decides when to load child module directories. HCL nested and dynamic blocks retain their attributes with nested paths. Dynamic blocks are inspected, not expanded.

Attributes keep raw expressions, traversals, the parsed expression and, when available, literal values. `internal/eval` works out expressions as far as the files allow. Its inputs are variable defaults, the variable files Terraform loads itself, `--var-file`, locals and module inputs. Resource attributes, data sources, module outputs, `each`, `count`, `path` and `terraform` are unknown, and unknowns propagate. Functions that read files, the clock or randomness exist but always return unknown; nothing in the package performs I/O except reading variable files. Values are bounded (64 KiB, 1,024 elements, two nested loops) and anything larger becomes unknown.

Only `count`, `for_each`, regions, CIDR blocks, `map_public_ip_on_launch` and the `Name` tag are worked out. Variable values may be secret, so no other value is kept in the graph, and errors name a variable file without its content. A `count` or `for_each` of zero marks the node `Disabled`. An unsettled on/off condition gets an `optional` badge; any other unsettled number gets `×?`. References are followed through locals and module inputs; for a written-out object, one attribute does not stand for the whole. Index keys are omitted from reference addresses because instances are collapsed.

Local modules expand recursively. Resource addresses include their module scope. Inputs forward resource references into child variables; declared outputs forward references back to callers, including nested modules. Explicit `providers` mappings select the child provider region. Module `depends_on` applies to expanded child resources; a dependency on an expanded module resolves to its resource nodes. Module multiplicity is retained in child badges rather than instantiated.

Registry/git modules expand only when an existing `.terraform/modules/modules.json` supplies their directory. Otherwise they remain collapsed with source/version metadata. Recognised AWS VPC modules receive public/private tier containers, and references to their subnet outputs resolve to those tiers. This special case does not evaluate the module's implementation.

## Placement and edges

Containment uses AWS attribute semantics, not arbitrary dependency edges:

- Provider region → VPC → public/private/unknown subnet tier → resource.
- Public tiers use public-IP auto-assignment, an explicit default route to an internet gateway, a `Name` tag, or the resource name; private names identify private tiers. A tag that says anything wins over the resource name. Missing evidence becomes `subnets`.
- An `aws_default_subnet` sits in the default VPC declared or looked up beside it for the same provider. It counts as public, as AWS makes it, unless the files give it no public addresses or manage its main route table without an internet route.
- Resources spanning subnets in one tier sit in that tier. Resources spanning public and private tiers sit in their common VPC.
- IAM, Route53, CloudFront and S3 use `Global`, as a display convention. AWS types the catalog does not know sit in their region, or in a VPC when a subnet, VPC or security group attribute leads to one. The same attributes place collapsed modules. Non-AWS resources remain ungrouped plain nodes, without inferred AWS placement. A collapsed module is placed in an AWS region only when its source is evidently AWS: a registry address whose provider segment is `aws` (`namespace/name/aws`, optionally behind a registry hostname), or a repository named `terraform-aws-*`.
- Non-literal regions retain their expression label. Accounts are never inferred.

Edges point from a referencing resource to the resource it references. Multiple references share one edge with a count. Edges to a containing ancestor are omitted because nesting already expresses that relationship. Referenced containers survive pruning even when they have no contained resources.

## Plans and filtering

`--plan` accepts local `terraform show -json` output. Typed decoding retains only `resource_changes[].address`, `.type` and `.change.actions`; `before`, `after` and other values are skipped, not copied into the graph. `impact` is the exception described below. The CLI reads the bounded plan bytes in memory. Plans are never uploaded, and diagnostics avoid echoing rejected input values.

Instance keys collapse onto their resource address. Badges count records and actions from the supplied plan: pure deletes or `forget` entries are absent from the after-plan count, while replacements count in both create and destroy. Mixed instances use destroy-red over change-amber over create-green. `forget` is grey and explicitly means leaving infrastructure in place, not destroying it. Collapsed modules show aggregate plan-resource counts. Resources absent from configuration appear in a `Plan-only · placement unknown` container; values are not inspected to invent placement. A partial plan only supplies counts for the records it contains.

By default, IAM, data sources, security groups and security-group rules are hidden. `--show-iam`, `--show-data` and `--show-sg` restore their nodes and reference edges. References through hidden IAM/SG nodes become deduplicated badges on visible consumers. A data-source VPC (`data "aws_vpc"`) stays drawn as a container, labelled as a data source, while it holds visible nodes, and is pruned when empty. Published modules that create nothing, such as `cloudposse/label/null` or a CIDR calculator (`internal/catalog/modules.go`), are hidden with the data sources. When these rules would leave an empty picture, `render` draws what they hide and says so. Edges with hidden endpoints are removed; arbitrary new dependency edges are not invented.

Wiring (`internal/catalog/wiring.go`) folds into its owner: the resource an attribute names, the resource whose type it extends, or its only consumer. The edges of folded wiring move to the owner, except for permissions and policies. Shared wiring, wiring without a visible owner and planned removals stay drawn. When folded wiring has a planned change, its owner says so. `filter.Lost` checks that every declared resource is drawn, folded, switched off, or one of the hidden kinds above.

Types the catalog does not list still fold when their name ends in a joining word such as `_attachment` and they refer to something of the same service.

After naming, `internal/filter/repeats.go` merges repeats. Two regions merge when their nodes, badges, planned changes and arrows match once the region name is taken out of module names. Four or more leaf resources merge when their type, container, badges, planned change and arrows match. The surviving node lists what it stands for in `Repeats`. Attributes are not compared, so merged resources can differ in settings the diagram does not show.

Switched-off nodes are removed unless `--show-disabled` is set. With `--plan`, the plan decides: any resource it mentions is drawn. Empty synthetic containers are pruned, while visible real VPCs remain.

## Change impact

`internal/impact` walks the full graph backwards from what changes, before any display filtering. It uses the reference edges, the dependencies that diagrams leave out (`Graph.Nested`) and, for the types in `internal/catalog/effects.go`, the resource whose behaviour they change (`Node.Affects`). `--base` adds the nodes and edges of the earlier configuration. `plan.ReadDetails` is the one place that looks at `before` and `after`: it compares each top-level attribute and keeps the names of those that differ. The drawing passes the reached nodes to the display filter as `Options.Only`. See [change impact](impact.md).

## Rendering and I/O

The renderer emits nodes in sorted address order and quotes labels. D2 identifiers are derived from addresses so Terraform names cannot become D2 syntax. SVG uses the embedded D2 ELK or Dagre layout; the D2 text is the stable golden-test boundary. SVG bytes are not promised to be stable across dependency upgrades.

`internal/catalog/icons.go` chooses an icon by resource type, then by service prefix, by registry module name, or by kind of container. The icon path fetches catalog-selected HTTPS assets, caches them beneath `os.UserCacheDir()/edgemap`, and bundles local images into SVG. Fetch or icon-render failures fall back to plain shapes with warnings. `--no-icons` disables icon requests. The SVG compile reads cached local files, while the written `.d2` file refers to the public icon URLs, so it contains no machine paths. `--format d2` makes no requests.

Configuration files, the module manifest and plan input are limited to 16 MiB each. Plan action sequences are validated before annotation. Graph construction and plan overlay have a 10,000-node guardrail; module expansion is bounded by nesting depth. Non-regular files and file symlinks are skipped with warnings. Module directories are resolved separately; directory cycles and excessive nesting are diagnosed. These checks are not a filesystem sandbox: local module paths can reference directories outside the root.

Invalid syntax yields warnings and any recoverable declarations, not a claim that the resulting diagram is complete. Diagnostic summaries omit parser detail that could contain values. Raw expressions remain in memory; resource names, module sources and other displayed metadata can still be sensitive.
