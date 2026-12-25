# Vendored scripts

npm packages kept here and bundled by `cmd/build`, so that building Overwatch needs no Node.

## In Every Page
Unchanged copies, in `app.js`:

| File          | From                                                                              |
| ------------- | --------------------------------------------------------------------------------- |
| `htmx.js`     | [htmx.org](https://www.npmjs.com/package/htmx.org) 2.0.11, `dist/htmx.esm.js`     |
| `htmx-sse.js` | [htmx-ext-sse](https://www.npmjs.com/package/htmx-ext-sse) 2.2.4, `dist/sse.esm.js` |

To upgrade one, download its package from npm, check it against the registry's `integrity` value, replace the file and
its licence in `web/static/vendor/`, change the version here and run `task e2e`.

## In the Map
In `map.js`, which only the map page loads. `task vendor:map` makes both files and their licences from the npm packages, each checked against the integrity value pinned in `cmd/vendorjs`:

| File           | From |
| -------------- | ---- |
| `cytoscape.js` | [cytoscape](https://www.npmjs.com/package/cytoscape) 3.35.1, built from the package's own source with the [heap](https://www.npmjs.com/package/heap) 0.2.7 and [lodash](https://www.npmjs.com/package/lodash) 4.18.1 it imports. Its experimental WebGL renderer is left out: Overwatch doesn't use it, and it would take the script over its 150 KB budget |
| `dagre.js`     | [@dagrejs/dagre](https://www.npmjs.com/package/@dagrejs/dagre) 3.1.5, `dist/dagre.esm.js` unchanged |

To upgrade one, change its version and integrity in `cmd/vendorjs/main.go` (`npm view <package>@<version> dist.integrity` prints it), run `task vendor:map`, change the version here and run `task e2e`.
