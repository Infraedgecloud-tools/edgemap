# Change impact

`edgemap impact` answers one question: if this changes, what depends on it?

```sh
terraform show -json tfplan > plan.json
edgemap impact path/to/root --plan plan.json --base path/to/root-before --svg impact.svg
edgemap impact path/to/root --change aws_iam_policy.read
```

![Change impact example](examples/impact.svg)

Give it a plan, or name resources with `--change` to ask before there is one. It reads local files only, and a report makes no network requests. `--svg` fetches AWS icons once, as `render` does; `--no-icons` turns that off. Text goes to standard output; `--format json` gives the report below.

| Flag | Purpose |
| --- | --- |
| `--plan` | Local `terraform show -json` plan |
| `--change` | Resource address to suppose changed (repeatable, instead of `--plan`) |
| `--base` | The same root before the change. Needed to trace a removed resource, because the new files no longer mention it |
| `--svg` | Also draw the change and what it reaches |
| `--no-icons` | Draw plain boxes and make no network requests |
| `--format` | `text` or `json` |
| `--var-file` | As for `render` |

## What counts as depending

An effect travels from a resource to whatever refers to it, through locals, module inputs, module outputs, data sources and provider settings, such as a Kubernetes provider that is set up from a cluster. References alone miss a common case: a security group rule refers to its group, so nothing seems to depend on the rule. `internal/catalog/effects.go` lists types that change the behaviour of something they name:

- A rule reaches its security group and what uses it. It does not reach the group it lets in.
- A policy reaches a role through its attachment, and so the function that runs as that role.
- A NAT gateway reaches the subnets that are routed to it.
- A bucket policy that names a role does not make the bucket depend on that role.

What changes and what does not:

- An update on AWS or Azure that only changes `tags` or `tags_all` is listed but reaches nothing. Anything that finds resources by tag is not checked.
- A resource that Terraform forgets stays in the cloud, so it reaches nothing.
- A resource that is only created or removed is not listed as affected.

## Limits

A listed resource depends on the change. That does not mean it will break. A resource that is not listed is not proven safe:

- Hard-coded IDs, remote state, SSM lookups and other repositories leave no reference to follow.
- Traffic is not modelled. An ECS service does not count as something its load balancer depends on, unless an attachment says so.
- The types that act on something they name are a list kept by hand. An AWS attachment or policy that is not listed is matched by its name; another type may be missed.
- Instances share one entry, so a change to one subnet reaches what uses any subnet of that `for_each`.

`gaps` lists what the command knows it could not see: a changed resource the files do not declare, a collapsed module, a resource that the variable values switch off (with `--change`), a file that does not parse, or a plan that Terraform calls incomplete. A plan that ended in an error is refused, and so is JSON that is not a plan.

## JSON report

`schema_version` is `1.0`. New fields raise the second number; a change that could mislead a reader raises the first.

| Field | Meaning |
| --- | --- |
| `tool`, `tool_version` | `edgemap` and its version |
| `basis` | `plan` or `what-if` |
| `complete` | `false` when `gaps` is not empty. Do not treat such a report as proof that nothing else is affected |
| `gaps` | Sentences for a person |
| `summary.changes` | Planned instances by `create`, `update`, `replace`, `delete` and `forget`. A replacement counts once. Compare with your own count to check that both read the same plan |
| `summary.changed_resources` | Entries in `changed` |
| `summary.affected_resources` | Entries in `affected` |
| `summary.affected_not_in_plan` | Those that the plan leaves alone or only gives new tags |
| `changed[].action` | The most disruptive action among the instances |
| `changed[].effect` | `behaviour`, `labels` (tags only) or `state` (forgotten) |
| `changed[].attributes` | Names of changed attributes, never values. For a replacement, the ones that force it if the plan says |
| `changed[].found`, `.drawn_as` | Whether the files declare it, and the collapsed module that stands for it |
| `changed[].reaches` | How many affected resources depend on it |
| `affected[].distance`, `.path` | Steps from the nearest change, and one shortest chain to it |
| `affected[].causes`, `.worst_cause` | How many changes reach it, and the most disruptive action among them |
| `affected[].changing` | Whether the plan also updates or replaces it, in more than its tags |

Addresses carry no instance keys. The exit code is 0 for any report, whatever it says, and 1 when there is none. To gate a pipeline, read the report.

## Values in the plan

To tell a tags-only update from others, this command compares the `before` and `after` values in memory and keeps only the names of attributes that differ. No value is printed, drawn or logged. A plan whose secrets were masked first works too, as long as the masking still shows where a value changed. If it hides that a setting changed beside a tag, the update looks like tags only.
