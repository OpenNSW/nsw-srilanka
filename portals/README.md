# Portals Workspace

A pnpm monorepo containing the NSW portal applications built with React and Radix UI.

> **📦 Using pnpm** - Faster installs, better disk usage, single lock file for the entire monorepo

## Quick Start

```bash
# First time setup
make setup      # Installs pnpm (if needed) + all dependencies

# Start developing
make dev-trader # Start Trader app

# Quality checks & formatting
make lint       # Check for lint errors
make format     # Auto-fix lint and formatting issues
make type-check # Run TypeScript type checking

make help       # See all available commands
```

---

## Project Structure

```text
portals/
├── Makefile               # Team development commands
├── pnpm-workspace.yaml    # pnpm workspace configuration
├── pnpm-lock.yaml         # Single lock file for entire monorepo
├── package.json           # Root workspace configuration
├── tsconfig.json          # Shared TypeScript configuration
├── apps/                  # Applications
│   └── trader-app/        # Trader portal application
└── packages/              # Code the apps share
    └── platform/          # @portals/platform: generic portal code
```

## Apps

The `apps/` directory contains the portal applications. Each app is a standalone
project. Shared JSON Forms renderers are consumed from the published
`@opennsw/jsonforms-renderers` npm package.

**Current apps:**

- `trader-app` - Trader portal application

## Shared packages

The portals share code through `@opennsw/*` npm packages published from
[OpenNSW/ui-packages](https://github.com/OpenNSW/ui-packages); changes to them
are made there.

- `@opennsw/ui`: the generic components every portal can use (breadcrumbs,
  pagination, table rows, error states) and the design tokens they paint with.
  Only generic UI goes there: a component that knows about consignments, tasks
  or the app's config stays in the app. It does no translation: text comes in
  through props, and the fixed words (Previous, Next, Copy, Try Again) through
  `UiLabelsProvider`, which the app sets once with its translations. An app
  imports the tokens after Tailwind, in its CSS:

  ```css
  @import 'tailwindcss';
  @import '@opennsw/ui/theme.css';
  ```

- `@opennsw/theme`: paints a deployment's `branding.theme` (Radix scale names
  and step overrides) into Radix's CSS variables, which `@opennsw/ui`'s tokens
  read. `@opennsw/ui` holds only the token names, so the colors live in the
  deployment's config, not in code. An app calls its `applyTheme()` before its
  first render.

`packages/platform` is `@portals/platform`: portal code that any single window
can use, not only the trade single window. It lives in this workspace until all
of that code is in it, and then moves to OpenNSW/ui-packages. Its
[README](packages/platform/README.md) says what goes in and how an app uses it.

---

## Development Workflow

### Common Commands

```bash
# Development
make dev-trader     # Start Trader app

# Building
make build          # Build all workspaces
make build-trader   # Build Trader app only

# Code quality
make lint           # Run linter
make format         # Auto-fix linting issues
```

### Adding Dependencies

```bash
# To a specific app
pnpm --filter trader-app add axios

# To workspace root (dev dependencies)
pnpm add -w prettier -D
```

---

## Tech Stack

- **React** 19
- **Radix UI** - Unstyled, accessible component primitives
- **TypeScript** - Type safety
- **Vite** - Build tooling
- **pnpm** - Fast, efficient package manager

## Why pnpm?

- ⚡ **2x faster** than npm
- 💾 **30-50% less disk space** via content-addressable storage
- 🔒 **Stricter** - prevents phantom dependencies
- 🎯 **Single lock file** - better for monorepos
- ✅ **Industry standard** - used by Vue, Vite, Svelte, and more
