# Sharing on the Jianmu site

The site Worker serves artifact links at `/a/<id>`, shared routing groups
at `/g/<id>`, and the public group gallery at `/groups`. The site uses
`usejianmu.ai`, as configured in `wrangler.jsonc`. Published page content
is served from `a.usejianmu.ai` with a sandboxed origin. The content host
serves artifact files and assets only.

Before enabling sharing on the Worker, provision resources in the target
Cloudflare account and configure these bindings in `wrangler.jsonc`:

| Name | Resource |
| --- | --- |
| `SHARES` | R2 bucket for published files and uploaded assets |
| `SHARES_DB` | D1 database for artifact and routing-group metadata |
| `LIVE` | Durable Object binding for the Worker's `ShareLive` class |
| `LIVE_KEY` | Worker secret for signing collaboration tokens |
| `SHARE_ADMIN` | Optional Worker secret for authorized takedowns |
| `EMAIL` | Optional email delivery binding for visitor sign-in |

Add `a.usejianmu.ai` as a custom domain and add a Durable Object migration
that declares `ShareLive` as a new SQLite class. Use the D1 database ID,
R2 bucket name, and email sender provisioned for Jianmu. Resource IDs and
secrets from another site's deployment cannot be reused.

Run the Worker tests locally before deploying:

```sh
node --test site/shares.test.mjs site/live.test.mjs site/livedb.test.mjs site/groups.test.mjs
```

After deployment, publish a sample without private data, verify the public
link and its content host, then update and remove the sample. For live rooms,
verify two separate visitors can receive updates under the expected access
rules.
