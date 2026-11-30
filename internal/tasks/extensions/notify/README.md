# Notifications

Send an **email or SMS** when a workflow step completes — e.g. "applicant submits
an application → confirmation email is sent".

Two things to configure: **where to send** (gateway credentials) and **when to
send** (an `extensions` block on a step).

## 1. Gateway credentials — `notification.providers` in the server config

Set them under `notification.providers` in the server config. Restart the server
after changing it.

Every provider is optional. The dev configs leave the section commented out,
so a local stack needs no gateway credentials: the extension still runs and
logs each notification as skipped. A channel whose block is left out has no
provider, and a notification on it is logged as failed.

Email goes out through one of two providers, never both:

- `smtp` sends straight to an SMTP server, as below.
- `email` sends through PingMailer's API (`baseURL`, an `oauth2` `auth` block,
  `smtpHost`, `smtpPort`, `sender`). It needs a PingMailer that takes the
  rendered `subject`, `text_body` and `html_body`.

```yaml
notification:
  providers:
    smtp:
      host: smtp.example.com
      # port: 587 # optional: 587 for starttls, 465 for tls, 25 for none
      # tlsMode: starttls # starttls (default), tls or none
      username: no-reply@example.com
      password: "{{env:NOTIFICATION_SMTP_PASSWORD}}"
      sender: no-reply@example.com
    sms:
      baseURL: https://sms.example.com
      userName: "..."
      password: "{{env:NOTIFICATION_SMS_PASSWORD}}"
      sidCode: "..."
```

Keep secrets out of the file: any value may be a `"{{env:NAME}}"` (environment
variable) or `"{{file:/run/secrets/name}}"` (file contents) placeholder,
resolved at startup.

## 2. Sending on a step — the `extensions` block

```json
"extensions": [
  {
    "id": "notification",
    "phase": "POST_RESUME",
    "properties": {
      "channel": "email",
      "subject": "Application received",
      "body": "Your application is now under review."
    }
  }
]
```

| Property      | Required | What it is                                    |
| ------------- | -------- | --------------------------------------------- |
| `channel`     | yes      | `"email"` or `"sms"`.                         |
| `body`        | yes\*    | Message text. SMS uses only this.             |
| `subject`     | email    | Email subject.                                |
| `html_body`   | no       | HTML body, email only (auto-escaped).         |
| `template_id` | no       | Personalised template instead of inline text. |
| `task_code`   | no       | Label shown in logs.                          |

\* `body`/`subject`/`html_body` may come from `template_id` instead of inline.

**`phase`:** use `POST_RESUME` — sends in the background, a failure is logged but
never blocks the workflow. (`PRE_RESUME` sends before the step finishes and a
failure stops the step; use only if the message is required for completion.)

## Recipient

The recipient is **not** set on the extension. The completing step's form must
include a field named `notifyRecipient`; its submitted value is used as the
address. The field is optional: if it's missing or empty, nothing is sent and
the workflow continues (logged at `Info` as a skip, not an error).

## Personalised messages — `template_id`

Instead of static `subject`/`body`, point `template_id` at a template document
to weave in data the applicant entered. The document is JSON with up to three
[Go template](https://pkg.go.dev/text/template) fields:

```json
{
  "subject":   "Application received — {{.userform.applicant_name}}",
  "body":      "Dear {{.userform.applicant_name}}, your application is under review.",
  "html_body": "<p>Dear {{.userform.applicant_name}}, your application is under review.</p>"
}
```

- **Data** = accumulated workflow state, namespaced by each step's
  `output_namespace`. With `"output_namespace": "userform"`,
  `{{.userform.applicant_name}}` is the applicant's name.
- **Per field, template wins over the inline fallback.** No `template_id` → the
  inline fields are used directly.
- **A missing variable errors** (`{{.userform.typo}}` fails rather than rendering
  blank) — a broken template is caught, not sent half-empty.
- **`html_body` is auto-escaped**; `subject` and `body` are plain text.

**Register the document** in the artifacts `manifest.json` as a `generic_template`
whose `id` matches `template_id`, then restart the server. The artifact loader
fetches the manifest and templates at startup:

```json
{
  "id": "application-received--notification",
  "kind": "generic_template",
  "loader": "local",
  "path": "application/notification_email.json"
}
```
