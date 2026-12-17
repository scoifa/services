# Rehearse handing a project back to its owner

Use the invented route guide from the [publishing rehearsal](publishing-rehearsal.md).
Its export is a directory of static files in open formats. The sample
contains `index.html` with inline CSS. A larger approved revision can also
include supported CSS, text and image files. The project owner receives a
copy of the approved revision. The operator's catalog, account details,
backups and logs follow separate handover or retention decisions.

## Deliver and check an export

1. The project owner identifies the revision they want and agrees on a
   destination with the operator. Use a fresh local directory for a rehearsal.
2. Use `lab export v1 "$demo/export"` from the
   [prototype exercise](../README.md#try-the-static-publishing-prototype).
   Compare `index.html` with the original approved source using `cmp`.
3. Copy the export into a clean recipient directory. Stop the publisher and
   open the copied `index.html` in a browser. Check the title, text and
   in-page link. In a real delivery, the owner confirms that the files open
   and cover the revision they requested.

The synthetic rehearsal checked that the recipient copy matches the
original source and opens offline without the publisher running.

## Record a retirement decision

The primary operator records who accepted the export and agrees a retirement
date and any continuing obligations with the owner. The primary and backup
operators verify the service can be paused, remove obsolete access, and
agree how to dispose of approved live copies. They review backup and log
retention against the pilot's stated purpose and existing rules. Record each
approved retention reason and review date in the appropriate private record.
Use the [privacy notice](https://github.com/scoifa/.github/blob/main/PRIVACY.md)
and [backup guide](https://github.com/scoifa/infra/blob/main/docs/backups.md).
