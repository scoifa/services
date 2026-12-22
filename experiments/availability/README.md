# Compare a status notice with a service list

**Student task** Find out whether a service can be used now or when to
check again. The existing alternative is a time-stamped notice linked
from an existing project page or guide.

**Experiment** Compare one incident notice with a per-service list using
invented services and a fixed clock. Stop after checking all four labels,
the stale and empty scenarios, and keyboard operation at narrow and wide
widths. This experiment uses local files and fixture data.

From the services checkout, run:

```sh
python3 -m http.server 8080 --bind 127.0.0.1 --directory experiments/availability
```

Open `http://127.0.0.1:8080/`. Read the example incident notice and the
mixed results. Use Tab to focus the scenario selector and arrow keys to
try the other cases.

| Scenario | Expected result |
| --- | --- |
| Mixed results | The list contains available, unavailable, stale and unknown labels. Two checks are current. |
| Only old checks | Both observations are labeled stale, and the summary says there is no current data. |
| No checks | There are no service rows, and the summary says there is no current data. |

Stop the local server with Ctrl+C.

Chromium verified keyboard operation, visible focus and layout at 320 and
1200 CSS pixels. At the 30-minute cutoff a check was stale. Invalid and
future timestamps were unknown. The stale and empty scenarios made no
current-availability claim.

## Check the expiry boundary

Run this from the services checkout with Node.js 22 or newer. It uses the
same fixed demo clock as the page and needs no server or package install.

```sh
node --test experiments/availability/status.test.cjs
```

Both successful and failed checks stay current until the last millisecond
before 30 minutes. At 30 minutes they become stale. A missing, invalid or
future observation stays unknown.

## Compare the two approaches

The notice answers what happened to one named service and when the next
update is due. The list makes it easier to compare several services and
shows missing or expired observations explicitly. A notice is enough
when there is one affected service and a maintainer can post a clear next
update. Consider a separate status view once students repeatedly need to
compare multiple real services and operators can keep the timestamps fresh.

For an approved real service, the primary operator would post the notice
and expected update time. The backup operator would take over if the
first operator is unavailable. Record confirmed outcomes through the
[maintainer handbook](https://github.com/scoifa/.github/blob/main/docs/maintainers.md)
and keep sensitive reports in the existing private channels.
