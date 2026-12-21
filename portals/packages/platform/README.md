# @portals/platform

Portal code that any single window can use, not only the trade single window. It works with the APIs of OpenNSW/core's `platform` module.

When all of that code is here, the package moves to [OpenNSW/ui-packages](https://github.com/OpenNSW/ui-packages) and is published to npm.

## What goes in

- Code that any single window needs. Code, tests and docs name no consignment, CHA or other term from one deployment.
- No imports from an app. The package's type-check fails on an import of any file outside the package, by the app's `@/` alias or by a relative path.
- No translation. Text comes in through props, or through a labels provider that the app fills from its translations.

## Use it in an app

1. Add it to the app's dependencies:

   ```json
   {
     "dependencies": {
       "@portals/platform": "workspace:*"
     }
   }
   ```

2. Import its styles after Tailwind, in the app's CSS, so that Tailwind generates the classes the package uses:

   ```css
   @import 'tailwindcss';
   @import '@portals/platform/styles.css';
   ```

Vite compiles the package's TypeScript source, so it has no build step.

## What it holds

- `humanizeStatus(status)` turns a status code such as `PENDING_USER` into `Pending User`. Use it for a status that has no translation.

## Checks

From `portals/`:

```sh
pnpm --filter @portals/platform lint
pnpm --filter @portals/platform type-check
pnpm --filter @portals/platform test
```
