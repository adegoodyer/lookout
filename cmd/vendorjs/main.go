// Command vendorjs makes the map's libraries in web/ts/vendor from their npm packages, with no Node:
//
//   - cytoscape.js: Cytoscape.js built from its package's own source, without its experimental WebGL renderer. Nothing
//     turns that renderer on, and without it the map's script fits its budget
//   - dagre.js: the package's dist/dagre.esm.js, unchanged
//
// It writes their licences to web/static/vendor too. Each package is checked against the integrity value pinned here,
// which is the registry's. The result is committed, so building overwatch never runs this.
//
//	go run ./cmd/vendorjs     (task vendor:map)
//
// To upgrade: change a version and its integrity (npm view <package>@<version> dist.integrity), run it, then task e2e.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/evanw/esbuild/pkg/api"
)

type pkg struct{ name, version, integrity string }

var packages = []pkg{
	{"cytoscape", "3.35.1", "sha512-Eq7vF+RzjDVmUrfm/FpgVHHhnHKEjHLhbLlvbLfsUnDYgQHZ3WoQzMUWPz5F5OCDSBmoobMmL5xGqvrPOmzcAg=="},
	{"@dagrejs/dagre", "3.1.5", "sha512-KPbJ8C3/hnevW2itK2B9+xXd8lL6Z6zYqQiMWQ1syhSPSpjP//JOAGPz+jK2aJpfdc6JFAF8gAXIZEohacVJrw=="},
	// what Cytoscape's source imports
	{"heap", "0.2.7", "sha512-2bsegYkkHO+h/9MGbn6KWcE45cHZgPANo5LXF7EvWdT0yT2EguSVO1nDgU5c8+ZOPwp2vMNa7YFsJhVcDR9Sdg=="},
	{"lodash", "4.18.1", "sha512-dMInicTPVE8d1e5otfwmmjlxkZoUpiVLwyeTdUsi/Caj/gfzzblBcCE5sRHV/AsjuCmxWrte2TNGSYuCeCq+0Q=="},
}

const (
	scriptDir   = "web/ts/vendor"
	licenceDir  = "web/static/vendor"
	maxUnpacked = 64 << 20
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "vendorjs:", err)
		os.Exit(1)
	}
}

func run() error {
	if _, err := os.Stat(scriptDir); err != nil {
		return errors.New("run it from the repository's root - " + scriptDir + " not found")
	}
	tmp, err := os.MkdirTemp("", "overwatch-vendor-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	modules := filepath.Join(tmp, "node_modules")
	for _, p := range packages {
		if err := fetch(p, filepath.Join(modules, filepath.FromSlash(p.name))); err != nil {
			return fmt.Errorf("%s %s: %w", p.name, p.version, err)
		}
		licence, err := os.ReadFile(filepath.Join(modules, filepath.FromSlash(p.name), "LICENSE"))
		if err != nil {
			return err
		}
		if err := write(filepath.Join(licenceDir, "LICENSE-"+path.Base(p.name)+".txt"), licence); err != nil {
			return err
		}
	}
	js, err := cytoscape(tmp)
	if err != nil {
		return err
	}
	if err := write(filepath.Join(scriptDir, "cytoscape.js"), js); err != nil {
		return err
	}
	dagre, err := os.ReadFile(filepath.Join(modules, "@dagrejs", "dagre", "dist", "dagre.esm.js"))
	if err != nil {
		return err
	}
	return write(filepath.Join(scriptDir, "dagre.js"), dagre)
}

// cytoscape bundles the package's source into one readable module, with nothing in place of the WebGL renderer.
func cytoscape(dir string) ([]byte, error) {
	const webgl = "/webgl/drawing-redraw-webgl.mjs"
	left := 0
	res := api.Build(api.BuildOptions{
		AbsWorkingDir: dir,
		EntryPoints:   []string{"node_modules/cytoscape/src/index.mjs"},
		Bundle:        true,
		Format:        api.FormatESModule,
		Target:        api.ES2022,
		Define:        map[string]string{"process.env.VERSION": `"` + packages[0].version + `"`, "process.env.NODE_ENV": `"production"`},
		Banner: map[string]string{"js": "// Cytoscape.js " + packages[0].version + " without its WebGL renderer, made by cmd/vendorjs - don't edit it.\n" +
			"// Copyright (c) 2016-2026, The Cytoscape Consortium. MIT: web/static/vendor/LICENSE-cytoscape.txt"},
		LogLevel: api.LogLevelSilent,
		Plugins: []api.Plugin{{Name: "no-webgl", Setup: func(b api.PluginBuild) {
			b.OnLoad(api.OnLoadOptions{Filter: `drawing-redraw-webgl\.mjs$`}, func(a api.OnLoadArgs) (api.OnLoadResult, error) {
				if !strings.HasSuffix(filepath.ToSlash(a.Path), webgl) {
					return api.OnLoadResult{}, nil
				}
				left++
				nothing := "export default {};"
				return api.OnLoadResult{Contents: &nothing}, nil
			})
		}}},
	})
	if len(res.Errors) > 0 {
		return nil, fmt.Errorf("esbuild:\n%s", strings.Join(api.FormatMessages(res.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage}), "\n"))
	}
	if left != 1 || len(res.OutputFiles) != 1 {
		return nil, errors.New("the WebGL renderer isn't where it was - look at the package's src/extensions/renderer/canvas")
	}
	return res.OutputFiles[0].Contents, nil
}

// fetch downloads a package, checks it and unpacks it into dir.
func fetch(p pkg, dir string) error {
	url := "https://registry.npmjs.org/" + p.name + "/-/" + path.Base(p.name) + "-" + p.version + ".tgz"
	client := &http.Client{Timeout: time.Minute}
	res, err := client.Get(url) //nolint:noctx // a one-off download in a tool, bounded by the client timeout
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxUnpacked))
	if err != nil {
		return err
	}
	sum := sha512.Sum512(b)
	if got := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); got != p.integrity {
		return fmt.Errorf("integrity %s, want %s - not using it", got, p.integrity)
	}
	return unpack(b, dir)
}

// unpack writes a package's files. Every name starts with package/, and os.Root keeps them all inside dir.
func unpack(b []byte, dir string) error {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a temporary folder of public files
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tr := tar.NewReader(io.LimitReader(zr, maxUnpacked))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, name, ok := strings.Cut(h.Name, "/")
		if h.Typeflag != tar.TypeReg || !ok {
			continue
		}
		content, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		if err := root.WriteFile(name, content, 0o644); err != nil {
			return err
		}
	}
}

func write(file string, b []byte) error {
	fmt.Printf("  %-44s %7d bytes\n", file, len(b))
	return os.WriteFile(file, b, 0o644) //nolint:gosec // public files
}
