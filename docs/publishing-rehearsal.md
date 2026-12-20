# Rehearse a review-and-publish workflow

Test what an independent publisher adds for editors who could otherwise
use the [self-service Pages guide](https://scoifa.github.io/website/publish/).
Stop after proving preview, rejection, update and rollback with invented
content on loopback.

Run the [static publishing prototype](../README.md#try-the-static-publishing-prototype)
in a disposable workspace. The rehearsal used the website starter with an
invented route guide title, Go 1.26.12 and x86-64 Linux with external
networking disabled.

| Action | Verified result |
| --- | --- |
| Submit and preview `v1`, then approve and publish it | The preview and served release show the original title. |
| Submit and preview `declined`, then reject it | The proposal shows the edited title. The served release still shows the original title after rejection. |
| Submit the edit as `v2`, approve and publish it | The served release shows the edited title. |
| Roll back to `v1` and export it | The served release shows the original title and the export matches the source byte for byte. |

## Troubleshooting

| Workflow stage | Mistake | Observed message | Safe recovery |
| --- | --- | --- | --- |
| Release | Publish a pending revision | `publish requires a approved revision. Check "troubleshoot-test"` | Preview the revision, approve it, then publish it. |
| Release | Publish a revision that does not exist | `publish requires a approved revision. Check "nonexistent-revision"` | Check the revision name and submit the revision if it has not been created. |
| Export | Export inside the publishing state directory | `export to a new directory outside the publishing state` | Choose a new destination outside the publishing state directory. |

**Note:** When a revision does not exist, the CLI currently returns a generic approval-status error instead of explicitly reporting that the revision was not found. Check the revision name before retrying, and submit it if it has not been created.

With self-service Pages, an editor commits the update and verifies the
deployment. The operator model adds a handoff from editor to operator and a
return handoff with the published result. The operator reviews the preview,
chooses approve or reject, publishes an approval and checks the release.
A rollback adds recovery and another release check. The automated rehearsal
measured machine execution. Human review and waiting time remain unmeasured.

Keep self-service as the default. Consider a separate managed pilot when
users demonstrate a recurring need for an independent publisher that their
current tools cannot meet. Apply the [readiness checklist](pilot-readiness.md)
before accepting real content or changing the network boundary.
