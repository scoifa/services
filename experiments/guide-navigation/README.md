# Compare a guide index with a title filter

**Task** Find the instructions for a common publishing or lab question.
Use SCOIFA's public guides as the source. Compare the existing alternative
of grouped links with a small local title filter, then stop after checking
the five questions and one synonym.

```sh
python3 -m http.server 8080 --bind 127.0.0.1 --directory experiments/guide-navigation
```

Open `http://127.0.0.1:8080/`. With the filter empty, use Tab to find
each link by topic. Then type the sample filter word and Tab to the
remaining link. Compare its destination with the table.

| Question | Filter word | Expected source |
| --- | --- | --- |
| How do I publish from a repository? | `publish` | [Publish with GitHub Pages](https://scoifa.github.io/website/publish/#publish) |
| How do I pass the page to a new editor? | `hand over` | [Hand over and recover](https://scoifa.github.io/website/publish/#handover) |
| How do I start a local HTTP listener? | `web server` | [Start the site](https://github.com/scoifa/infra/blob/main/docs/first-lab.md#start-the-site) |
| How do I recover from a broken host change? | `configuration` | [Recover](https://github.com/scoifa/infra/blob/main/docs/operations.md#recover) |
| How do I practise restoring a backup? | `backup` | [Rehearse without a device](https://github.com/scoifa/infra/blob/main/docs/backups.md#rehearse-without-a-device) |

Try `transfer ownership` for the handover question. The exact-word filter
returns no matches. The grouped index still offers the relevant Publishing
link. Clear the field to recover the full list. Neither route copies answer
text. They use the same links, so a change to the answer at an existing
anchor reaches both routes. If a source heading moves, update its link once.

In Chromium at 320 CSS pixels, the five filter terms each left one link
that could be focused by keyboard and matched the expected destination.
The synonym returned no matches. Both the unfiltered index and the filter
opened the same updated publishing answer from a mocked source response.

**Recommendation** Improve the grouped index first. The title filter
reduces the number of links for a known word, but misses a common synonym
and adds a control to maintain. The website maintainer owns the index and
checks links when a source maintainer moves a guide or heading. Consider
more search only after learners repeatedly miss answers in the index.

Stop the local server with Ctrl+C.
