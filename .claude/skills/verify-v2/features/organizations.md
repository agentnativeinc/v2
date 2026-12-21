# Organizations

An organization on v2.video owns videos together with the people in it. `v2 orgs` lists the user's, `v2 push --org <handle>` makes a new video one's, and `v2 move <handle>` or `v2 move --personal` moves a video that is on v2.video already. `v2 clone` says when a video belongs to the user's organization and whether they can push main or only branches. Needs a backend that has the feature.

## Sub-features

- `orgs-none` prints `You aren't in an organization on v2.video. Make one there: <link>`.
- `orgs-list` prints `Your organizations on v2.video:`, then `<handle> (<name>): <role>, <used> of <limit> used` for each.
- `orgs-push` prints the push line, then `this video belongs to <name>: everyone in it can watch it and push branches of it`.
- `orgs-push-refused` exits 1 before anything uploads: a handle the user isn't in, a blank one, `--folder` as well, or a video on v2.video already (it names `v2 move`).
- `orgs-personal-hint` adds `this video is in your own account. ...` to a first push without `--org`, only for people in an organization, and never on a later push.
- `orgs-move` prints `this video is in <name> now: <link>`, or `moving to <name>: v2.video is still copying its files ...` for a long one.
- `orgs-clone` prints `this video belongs to <name>, and you can push main` to an owner of the organization and to the member who made the video, and `... you can push branches of it` to other members. Everyone but the video's maker also gets `this is someone else's project`.

## How to get to it (user POV)

- `v2 orgs`, then `v2 push --org <handle>` in a project that was never pushed.
- `v2 move <handle>` and `v2 move --personal` in a pushed one.
- On the site, the video is on the organization's page and its address starts with the organization's handle.

## Driving it with scripts/verify.sh

Preconditions:

- Everything [push-and-clone.md](./push-and-clone.md) needs, on a backend that has organizations.
- Two test users, each with their own `V2_VERIFY_DIR` as in [folders.md](./folders.md): `<owner>` owns the organization `<org>`, `<member>` is a member of it. Make it on the site.
- `P="$V2_VERIFY_DIR/work/orgs"` has one saved version and a `README.md` starting `# <unique name>`.

- **List.** As each user, `scripts/verify.sh run "$P" orgs` shows `<org>` with that user's role.
- **Refused.** `push --org nobody-here` exits 1 with `you're not in an organization called nobody-here`; `push --org <org> --folder A` exits 1.
- **Push.** As `<member>`, `push --org <org>` prints `pushed v1: <site>/<org>/<project>`. The organization's storage in `orgs` grows; the member's own doesn't. `push --org <org>` again exits 1 and names `v2 move`.
- **Clone as an owner.** As `<owner>`, clone `<org>/<project>`: `you can push main`, and `this is someone else's project`. Save on main and push: `pushed v2`.
- **Clone as another member.** `<owner>` pushes a second video to `<org>`; as `<member>`, clone it. A save on main is refused; `branch`, `save` and `push` work.
- **Move.** As `<owner>`, `move --personal` prints a link under `<owner>`'s handle; as `<member>`, `sync` in their folder is refused. `move <org>` puts it back.

## Gotchas

- Only an owner of the organization moves its video out; the member who made it is refused.
- After a member's role changes on the site, `v2 sync` on main brings the new role into their folder.
