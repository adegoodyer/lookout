# Vendored scripts

Unchanged copies of two npm packages, bundled into `app.js` by `cmd/build` so that building lookout needs no Node:

| File          | From                                                                              |
| ------------- | --------------------------------------------------------------------------------- |
| `htmx.js`     | [htmx.org](https://www.npmjs.com/package/htmx.org) 2.0.11, `dist/htmx.esm.js`     |
| `htmx-sse.js` | [htmx-ext-sse](https://www.npmjs.com/package/htmx-ext-sse) 2.2.4, `dist/sse.esm.js` |

To upgrade one, download its package from npm, check it against the registry's `integrity` value, replace the file and
its licence in `web/static/vendor/`, change the version here and run `task e2e`.
