# The quality loop

Edgemap's fixtures are small and tidy; real Terraform is neither. This loop
measures the diagrams of real public projects, so that each change can be shown
to help.

## One round

1. Run the scorecard and write the diagrams somewhere you can look at them:

   ```sh
   go run ./internal/scorecard -icons -out /tmp/scorecard
   ```

   Open `/tmp/scorecard/index.html`. It downloads the projects once and only
   parses them; nothing in them is run.
2. Look at the worst diagrams. The score says where to look, not what is wrong.
3. Fix the most general cause. A rule that names one project is not a fix.
4. Check the claims the new diagram makes against that project's source.
5. Add a test for the behaviour, then run the scorecard again without `-icons`.
6. If the result is better, record it and add a line to the log below:

   ```sh
   go run ./internal/scorecard -write
   ```

CI runs the scorecard on every pull request, attaches the diagrams, and fails if
any project drops by more than a point.

## What is measured

| Part | Points | Meaning |
| --- | --: | --- |
| Text size | 50 | Size of the labels when the whole diagram fits a 1600×1000 screen. 10px and above scores in full |
| Labels | 30 | Share of boxes whose label is not repeated on another box |
| Recognition | 20 | Share of boxes whose AWS type the catalog describes |

Hiding things raises the text size, so the scorecard fails outright if a declared
resource is neither drawn, folded into a drawn owner, switched off, nor one of the
documented hidden kinds.

Eight of the 22 projects are held out. Do not tune against them: they show whether
an improvement carries over to code nobody looked at. If you do study one,
swap it for a fresh project.

The score does not see everything. It cannot tell whether an arrow is right or a
diagram is pleasant, which is why steps 2 and 4 are done by eye.

## Log

| Round | Change | Tuned on | Held out |
| --- | --- | --: | --: |
| 0 | Baseline | 54.7 | 73.2 |
| 1 | Work out counts and regions; follow references through locals | 75.9 | not recorded |
| 2 and 3 | Fold wiring, name `this` after its module, place modules, wider catalog | 94.8 | 84.4 |
| 4 | Colours, icons beside text, automatic direction | 97.0 | 85.6 |
| 5, before | `secure-baseline` and `eks-sso` move to the tuned set; two unseen projects replace them | 91.3 | 91.4 |
| 5 | Draw identical regions and interchangeable siblings once; fold unlisted attachments | 95.8 | 92.5 |
| 6 | Icons for whole services, modules and containers; tinted boxes; boxes sized to their text | 95.8 | 92.5 |
| 7 | Closer spacing; default VPCs as containers | 97.7 | 95.3 |
| 8 | D2 0.12 with closer arrows; VPCs and helper modules of other publishers | 98.6 | 97.8 |
| 8, after | Four unseen projects join, two of them held out | 97.6 | 97.3 |

Round 6 changes only what icons look like, so the standard run, which has none,
does not move. With `-icons` it went from 94.0 to 94.8 on the tuned projects and
from 90.4 to 91.0 on the held-out ones.

Round 7 brings boxes and arrows closer together, so that the same diagram shows
larger text, and draws default VPCs as containers with their subnets inside. It
scores 97.7 on the tuned projects and 95.3 on the held-out ones, and no project
lost points. With `-icons` it scores 96.7 and 94.2.

Round 8 drew all 474 Terraform folders of eleven public repositories that the
loop had never used. None failed, but looking at the pictures showed five faults:
a VPC stayed empty when a module output had the name of a resource type, three
icons were refused, an IAM-only folder gave a blank picture, a folder without
Terraform files gave a blank picture without a word, and modules that only make
names or address ranges filled the diagram. With `-icons` the 22 projects score
96.8 and 94.4.

## Next

- **Dense stacks.** `ecs-fullstack` scores 84 and `secure-baseline` 90, both on
  text size. Long arrows between regions and `Global` take the most room.
- **Arrows behind icons.** An arrow into a container can pass behind its icon.
