package microdocs

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validGuideLabel(label string) bool {
	return utf8.ValidString(label) && utf8.RuneCountInString(label) <= 200 &&
		strings.TrimSpace(label) != "" && strings.IndexFunc(label, unicode.IsControl) < 0
}

func validGuideFields(guides []Guide) bool {
	keys := make(map[string]bool)
	for _, guide := range guides {
		if !validProduct(guide.Key) || keys[guide.Key] || !validGuideLabel(guide.Title) || len(guide.Roots) == 0 {
			return false
		}
		keys[guide.Key] = true
		for _, labels := range []map[string]string{guide.GroupLabels, guide.ArticleLabels} {
			for _, label := range labels {
				if !validGuideLabel(label) {
					return false
				}
			}
		}
	}
	return len(guides) > 0
}

func (snap snapshot) checkLiveGuides(tree map[string]Document) error {
	for _, list := range snap.Generations {
		if len(list) == 0 {
			continue
		}
		for _, config := range list[len(list)-1].Guides {
			if err := checkGuideTree(config, tree); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkGuideTree walks each subtree once, even for deeply nested articles.
func checkGuideTree(config GuideConfig, tree map[string]Document) error {
	children := make(map[string][]string)
	roots := make(map[string]bool)
	for _, d := range tree {
		if d.Product != config.Product || d.Locale != config.Locale {
			continue
		}
		if d.ParentID == "" {
			roots[d.Slug] = true
		} else {
			parent := tree[d.ParentID].Slug
			children[parent] = append(children[parent], d.Slug)
		}
	}
	for _, guide := range config.Guides {
		for _, root := range guide.Roots {
			if !roots[root] {
				return fmt.Errorf("%w: missing or overlapping guide root %s", ErrInvalid, root)
			}
			delete(roots, root)
		}
		members := make(map[string]bool)
		queue := append([]string(nil), guide.Roots...)
		for len(queue) != 0 {
			slug := queue[0]
			queue = append(queue[1:], children[slug]...)
			members[slug] = true
		}
		hidden := make(map[string]bool)
		for _, slug := range guide.Hidden {
			// In an acyclic tree with no hidden leaves, each hidden group
			// necessarily leads to at least one visible descendant.
			if !members[slug] || hidden[slug] || len(children[slug]) == 0 {
				return fmt.Errorf("%w: hidden guide article %s", ErrInvalid, slug)
			}
			hidden[slug] = true
		}
		if !members[guide.Landing] || hidden[guide.Landing] {
			return fmt.Errorf("%w: guide landing %s", ErrInvalid, guide.Landing)
		}
		for _, labels := range []map[string]string{guide.GroupLabels, guide.ArticleLabels} {
			for slug := range labels {
				if !members[slug] {
					return fmt.Errorf("%w: guide label %s", ErrInvalid, slug)
				}
			}
		}
	}
	if len(roots) != 0 {
		return fmt.Errorf("%w: unassigned guide roots", ErrInvalid)
	}
	return nil
}
