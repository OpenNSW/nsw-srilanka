# Guides

Step-by-step procedures for operating a TNSW deployment.

For how TNSW works and every setting it reads, see the [technical reference](../reference/README.md).

| Guide                                                                   | Use it to                                                                                                            |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| [Onboarding a trader or CHA company](onboarding-traders-and-chas.md)    | Add a private-sector company and its users, in ThunderID and in the TNSW database (`otc`)                            |
| [Onboarding an agency-mode agency](onboarding-agency-mode-agencies.md)  | Stand up an agency on this codebase (`mode: agency`): ThunderID, database, Temporal, Helm release, officer portal    |
| [Configuring portal logos and branding](configuring-portal-branding.md) | Set up logos, titles, hero background and footer links via `frontend.branding` in the `lk-tnsw` Helm chart           |
| [Adding validation to a form](form-validation.md)                       | Write a form's rules (required, text, numbers, dates, read-only values, lists, files) and know where each is checked |
