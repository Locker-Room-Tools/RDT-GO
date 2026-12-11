package add

import (
	"errors"

	"go.yaml.in/yaml/v3"
)

type batchAliasBudget struct {
	nodes, bytes int
}

func (budget *batchAliasBudget) expand(root *yaml.Node) (*yaml.Node, error) {
	active := make(map[*yaml.Node]bool)
	var clone func(*yaml.Node, int, bool) (*yaml.Node, error)
	clone = func(source *yaml.Node, depth int, throughAlias bool) (*yaml.Node, error) {
		if throughAlias {
			size := len(source.Value) + len(source.Tag) +
				len(source.HeadComment) + len(source.LineComment) + len(source.FootComment)
			budget.nodes--
			// Limit copies by depth, text size, and nodes before allocating their children.
			if depth > 100 || len(source.Content) > budget.nodes || size > budget.bytes/(depth+1) {
				return nil, errors.New("preset YAML alias expansion exceeds the batch limit")
			}
			budget.bytes -= size * (depth + 1)
		}
		if source.Kind == yaml.AliasNode {
			if active[source.Alias] {
				return nil, errors.New("cyclic alias in preset YAML")
			}
			active[source.Alias] = true
			target, err := clone(source.Alias, depth+1, true)
			delete(active, source.Alias)
			if err != nil {
				return nil, err
			}
			target.HeadComment, target.LineComment, target.FootComment = source.HeadComment, source.LineComment, source.FootComment
			return target, nil
		}
		node := *source
		// Resolve aliases before sections are combined, while each anchor still belongs to its own preset.
		node.Anchor = ""
		if len(source.Content) != 0 {
			node.Content = make([]*yaml.Node, len(source.Content))
			for i, child := range source.Content {
				copied, err := clone(child, depth+1, throughAlias)
				if err != nil {
					return nil, err
				}
				node.Content[i] = copied
			}
		}
		return &node, nil
	}
	return clone(root, 0, false)
}
