package provider

import (
	"slices"
	"strings"
)

func (g Group) Classifiers() []string {
	if g.Classifier == "" {
		return nil
	}
	return append([]string{g.Classifier}, g.ClassifierMore...)
}

func (g *Group) SetClassifiers(list []string) {
	var out []string
	for _, classifier := range list {
		if classifier = strings.TrimSpace(classifier); classifier != "" && !slices.Contains(out, classifier) {
			out = append(out, classifier)
		}
	}
	g.Classifier, g.ClassifierMore = "", nil
	if len(out) > 0 {
		g.Classifier = out[0]
	}
	if len(out) > 1 {
		g.ClassifierMore = out[1:]
	}
}

func (g *Group) MapClassifiers(mapper func(string) string) {
	list := g.Classifiers()
	if list == nil {
		list = slices.Clone(g.ClassifierMore)
	}
	for index, classifier := range list {
		list[index] = mapper(classifier)
	}
	g.SetClassifiers(list)
}

func (g Group) ClassifiesWith(ref string) bool {
	return ref != "" && (g.Classifier == ref || slices.Contains(g.ClassifierMore, ref))
}
