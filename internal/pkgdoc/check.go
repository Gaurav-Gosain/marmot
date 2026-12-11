package pkgdoc

import (
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	hrefRE = regexp.MustCompile(`(?:href|src)="([^"]*)"`)
	idRE   = regexp.MustCompile(` id="([^"]*)"`)
)

// CheckLinks checks every relative link and anchor in the HTML pages
// under dir and returns the broken ones as "page: link". A link that starts
// with / leaves the site, such as a link to a playground: it is not
// checked.
func CheckLinks(dir string) ([]string, error) {
	ids := map[string]map[string]bool{}
	idsOf := func(name string) map[string]bool {
		if m, ok := ids[name]; ok {
			return m
		}
		m := map[string]bool{}
		if b, err := os.ReadFile(name); err == nil {
			for _, s := range idRE.FindAllSubmatch(b, -1) {
				m[unescape(string(s[1]))] = true
			}
		}
		ids[name] = m
		return m
	}
	var bad []string
	err := filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".html") {
			return err
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, m := range hrefRE.FindAllSubmatch(b, -1) {
			link := unescape(string(m[1]))
			if seen[link] || link == "" || strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") || strings.HasPrefix(link, "/") {
				continue
			}
			seen[link] = true
			path, frag, _ := strings.Cut(link, "#")
			target := name
			if path != "" {
				p, err := url.PathUnescape(path)
				if err != nil {
					p = path
				}
				target = filepath.Join(filepath.Dir(name), filepath.FromSlash(p))
				if _, err := os.Stat(target); err != nil {
					bad = append(bad, rel(dir, name)+": "+link)
					continue
				}
			}
			if frag != "" && strings.HasSuffix(target, ".html") && !idsOf(target)[frag] {
				bad = append(bad, rel(dir, name)+": "+link)
			}
		}
		return nil
	})
	sort.Strings(bad)
	return bad, err
}

func rel(dir, name string) string {
	r, err := filepath.Rel(dir, name)
	if err != nil {
		return name
	}
	return filepath.ToSlash(r)
}

func unescape(s string) string {
	r := strings.NewReplacer("&amp;", "&", "&#34;", "\"", "&quot;", "\"", "&#39;", "'", "&lt;", "<", "&gt;", ">")
	return r.Replace(s)
}
