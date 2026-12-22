# @portals/platform

Portal code that any single window can use, not only the trade single window. It works with the APIs of OpenNSW/core's `platform` module.

When all of that code is here, the package moves to [OpenNSW/ui-packages](https://github.com/OpenNSW/ui-packages) and is published to npm.

## What goes in

- Code that any single window needs. Code, tests and docs name no consignment, CHA or other term from one deployment.
- No imports from an app. The package's type-check fails on an import of any file outside the package, by the app's `@/` alias or by a relative path.
- No translation. Text comes in through props, or through a labels provider that the app fills from its translations.

## Use it in an app

1. Add it to the app's dependencies. The app also needs the packages the package lists as `peerDependencies`.

   ```json
   {
     "dependencies": {
       "@portals/platform": "workspace:*"
     }
   }
   ```

2. Keep one copy of React in the app's Vite config. The package has its own copy for its tests.

   ```ts
   export default defineConfig({
     resolve: {
       dedupe: ['react', 'react-dom'],
     },
   })
   ```

3. Import its styles after Tailwind, in the app's CSS, so that Tailwind generates the classes the package uses:

   ```css
   @import 'tailwindcss';
   @import '@portals/platform/styles.css';
   ```

4. Before the first render, give the API client the app's user manager, from `createUserManager` in `@opennsw/auth`, and the API's base URL:

   ```ts
   import { configureHttp, getRequiredEnv } from '@portals/platform'

   configureHttp({ userManager, baseUrl: getRequiredEnv('API_BASE_URL') })
   ```

Vite compiles the package's TypeScript source, so it has no build step.

## What it holds

- `getEnv`, `getRequiredEnv` and `getBooleanEnv` read the runtime config that the app's `config.js` puts in `window.__APP_CONFIG__`.
- `http` sends API requests:
  - A request with `attachToken` carries the signed-in user's bearer token.
  - A request that fails throws an `HttpError`.
  - `configureHttp` sets the user manager and the API's base URL.
- `useQuery` loads data for a key and can poll it. `useMutation` runs a change and tracks whether it's pending. `useDebounce` holds back a value until it stops changing.
- `uploadFile` uploads a file through `/api/v1/storage`. `getDownloadUrl` gets a URL to download a saved file.
- `staticDataSearchService` is the search service for form fields whose `x-search.service` is `static-data`. `withManifestVersion` makes it load static data as a task's manifest version lists it.
- `PaginatedResponse` is the shape of a page of results.
- The functions' settings, options and results have exported types, such as `HttpSettings`, `RequestConfig`, `UseQueryOptions` and `DownloadUrlResponse`.
- `humanizeStatus(status)` turns a status code such as `PENDING_USER` into `Pending User`. Use it for a status that has no translation.

## Checks

From `portals/`:

```sh
pnpm --filter @portals/platform lint
pnpm --filter @portals/platform type-check
pnpm --filter @portals/platform test
```
