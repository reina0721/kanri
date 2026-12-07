package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/scan"
	"github.com/reina0721/kanri/backend/tools/extcatalog/internal/validate"
	"go.yaml.in/yaml/v3"
)

var (
	openAPIMethodOrder       = []string{"get", "post", "put", "patch", "delete", "head", "options"}
	openAPIPathItemFields    = []string{"summary", "description", "servers", "parameters"}
	openAPIComponentSections = []string{
		"securitySchemes",
		"schemas",
		"parameters",
		"requestBodies",
		"responses",
		"headers",
		"examples",
		"links",
		"callbacks",
		"pathItems",
	}
)

type componentRecord struct {
	owner string
	line  int
	node  *yaml.Node
}

type parsedFragment struct {
	operations map[string]map[string]*yaml.Node // path -> method(lower) -> operation mapping node
	pathFields map[string]map[string]*yaml.Node // path -> field -> value node
	components map[string]map[string]componentRecord
}

func writeOpenAPI(w io.Writer, root string, input scan.Inputs, target scan.Target) error {
	doc, err := assembleOpenAPI(root, input, target)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, doc)
	return err
}

// assembleOpenAPI merges openapi-base.yaml with every selected route-contributing
// leaf's openapi.yaml fragment via yaml.Node AST, merges leaf components, validates
// local #/... $ref targets across the assembled document, and enforces 1:1 route parity.
func assembleOpenAPI(root string, input scan.Inputs, target scan.Target) (string, error) {
	region := scan.Region{Active: map[string]bool{"": true}}
	for _, condition := range input.Conditions {
		region.Active[condition] = target.Allows(condition)
	}
	plan, err := validate.PlanFor(input, region)
	if err != nil {
		return "", err
	}
	if plan.Diagnostic != "" {
		return "", fmt.Errorf("profile %q: %s", input.Profile.ID, plan.Diagnostic)
	}

	// Map each selected route-contributing leaf path to its declared route IDs.
	leafRoutes := map[string]map[string]bool{}
	var leafOrder []string
	seenLeaf := map[string]bool{}
	for _, leaf := range input.Leaves {
		if !region.Active[leaf.Build] {
			continue
		}
		for _, u := range leaf.Manifest.Units {
			if _, selected := plan.Units[u.ID]; !selected {
				continue
			}
			for _, contrib := range u.Contributes {
				if contrib.Slot != "transport.http.routes" {
					continue
				}
				if !seenLeaf[leaf.Path] {
					seenLeaf[leaf.Path] = true
					leafOrder = append(leafOrder, leaf.Path)
					leafRoutes[leaf.Path] = map[string]bool{}
				}
				for _, id := range contrib.IDs {
					leafRoutes[leaf.Path][strings.TrimSpace(id)] = true
				}
			}
		}
	}
	slices.Sort(leafOrder)
	return assembleOpenAPIFromLeaves(root, leafOrder, leafRoutes)
}

func assembleOpenAPIFromLeaves(root string, leafOrder []string, leafRoutes map[string]map[string]bool) (string, error) {
	baseRel := "contracts/transport/openapi-base.yaml"
	basePath := filepath.Join(root, filepath.FromSlash(baseRel))
	baseBytes, err := os.ReadFile(basePath)
	if err != nil {
		return "", fmt.Errorf("read OpenAPI base skeleton %s: %w", basePath, err)
	}
	baseRoot, err := parseYAMLMapping(baseBytes, baseRel)
	if err != nil {
		return "", fmt.Errorf("parse OpenAPI base skeleton %s: %w", baseRel, err)
	}

	mergedComponents := map[string]map[string]componentRecord{}
	if baseComp := mappingLookup(baseRoot, "components"); baseComp != nil {
		baseParsed, err := extractComponents(baseComp, baseRel)
		if err != nil {
			return "", fmt.Errorf("OpenAPI base skeleton %s: %w", baseRel, err)
		}
		for sec, items := range baseParsed {
			mergedComponents[sec] = items
		}
	}

	mergedOps := map[string]map[string]*yaml.Node{}
	mergedPathFields := map[string]map[string]*yaml.Node{}
	var parityErrors []string
	var componentErrors []string

	for _, leafRel := range leafOrder {
		fragPath := filepath.Join(root, filepath.FromSlash(leafRel), "openapi.yaml")
		raw, err := os.ReadFile(fragPath)
		if err != nil {
			return "", fmt.Errorf("leaf %s contributes HTTP routes but lacks openapi.yaml: %w", leafRel, err)
		}
		frag, err := parseOpenAPIFragment(raw, leafRel)
		if err != nil {
			return "", fmt.Errorf("leaf %s openapi.yaml: %w", leafRel, err)
		}
		declared := leafRoutes[leafRel]
		documented := map[string]bool{}
		for p, methods := range frag.operations {
			for m, opNode := range methods {
				key := strings.ToUpper(m) + " " + p
				documented[key] = true
				if !declared[key] {
					parityErrors = append(parityErrors, fmt.Sprintf("%s: openapi.yaml documents undeclared route %q", leafRel, key))
				}
				if mergedOps[p] == nil {
					mergedOps[p] = map[string]*yaml.Node{}
				}
				if _, dup := mergedOps[p][m]; dup {
					parityErrors = append(parityErrors, fmt.Sprintf("%s: duplicate OpenAPI operation %q", leafRel, key))
				}
				mergedOps[p][m] = opNode
			}
		}
		for p, fields := range frag.pathFields {
			if mergedPathFields[p] == nil {
				mergedPathFields[p] = map[string]*yaml.Node{}
			}
			for field, valNode := range fields {
				if existing, exists := mergedPathFields[p][field]; exists && !yamlNodesEqual(existing, valNode) {
					parityErrors = append(parityErrors, fmt.Sprintf("%s: conflicting path-level field %q on %q", leafRel, field, p))
					continue
				}
				mergedPathFields[p][field] = valNode
			}
		}
		for key := range declared {
			if !documented[key] {
				parityErrors = append(parityErrors, fmt.Sprintf("%s: extension.json route %q missing from openapi.yaml", leafRel, key))
			}
		}

		for sec, items := range frag.components {
			if mergedComponents[sec] == nil {
				mergedComponents[sec] = map[string]componentRecord{}
			}
			for name, rec := range items {
				if prev, exists := mergedComponents[sec][name]; exists {
					if !yamlNodesEqual(prev.node, rec.node) {
						componentErrors = append(componentErrors, fmt.Sprintf(
							"conflicting component components.%s.%s between %s:%d and %s:%d",
							sec, name, prev.owner, prev.line, rec.owner, rec.line,
						))
					}
					continue
				}
				mergedComponents[sec][name] = rec
			}
		}
	}

	if len(parityErrors) > 0 {
		slices.Sort(parityErrors)
		return "", fmt.Errorf("OpenAPI route parity check failed (%d issues):\n  %s", len(parityErrors), strings.Join(parityErrors, "\n  "))
	}
	if len(componentErrors) > 0 {
		slices.Sort(componentErrors)
		return "", fmt.Errorf("OpenAPI component merge failed (%d issues):\n  %s", len(componentErrors), strings.Join(componentErrors, "\n  "))
	}

	assembledRoot := buildAssembledDocument(baseRoot, mergedComponents, mergedOps, mergedPathFields)
	if refErrs := validateLocalRefs(assembledRoot); len(refErrs) > 0 {
		slices.Sort(refErrs)
		return "", fmt.Errorf("OpenAPI $ref validation failed (%d issues):\n  %s", len(refErrs), strings.Join(refErrs, "\n  "))
	}

	return encodeYAMLDocument(assembledRoot)
}

func parseOpenAPIFragment(raw []byte, origin string) (*parsedFragment, error) {
	root, err := parseYAMLMapping(raw, origin)
	if err != nil {
		return nil, err
	}

	var pathsNode *yaml.Node
	var componentsNode *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		kNode, vNode := root.Content[i], root.Content[i+1]
		switch {
		case kNode.Value == "paths":
			pathsNode = vNode
		case kNode.Value == "components":
			componentsNode = vNode
		case strings.HasPrefix(kNode.Value, "x-"):
			// Allow vendor extension helper nodes (for example shared YAML anchors).
		default:
			return nil, fmt.Errorf("line %d: unsupported top-level key %q (expected 'paths' or 'components')", kNode.Line, kNode.Value)
		}
	}

	if pathsNode == nil || pathsNode.Kind != yaml.MappingNode || len(pathsNode.Content) == 0 {
		return nil, fmt.Errorf("no paths found under 'paths:'")
	}

	out := &parsedFragment{
		operations: map[string]map[string]*yaml.Node{},
		pathFields: map[string]map[string]*yaml.Node{},
		components: map[string]map[string]componentRecord{},
	}

	for i := 0; i+1 < len(pathsNode.Content); i += 2 {
		pathKey, pathVal := pathsNode.Content[i], pathsNode.Content[i+1]
		p := pathKey.Value
		if !strings.HasPrefix(p, "/") {
			return nil, fmt.Errorf("line %d: path key %q must start with '/'", pathKey.Line, p)
		}
		if pathVal.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("line %d: path item %q must be a mapping", pathVal.Line, p)
		}
		for j := 0; j+1 < len(pathVal.Content); j += 2 {
			itemKey, itemVal := pathVal.Content[j], pathVal.Content[j+1]
			lower := strings.ToLower(itemKey.Value)
			switch {
			case slices.Contains(openAPIMethodOrder, lower):
				if itemVal.Kind != yaml.MappingNode {
					return nil, fmt.Errorf("line %d: operation %s %s must be a mapping", itemVal.Line, strings.ToUpper(lower), p)
				}
				if out.operations[p] == nil {
					out.operations[p] = map[string]*yaml.Node{}
				}
				if _, dup := out.operations[p][lower]; dup {
					return nil, fmt.Errorf("line %d: duplicate method %q under path %q", itemKey.Line, lower, p)
				}
				out.operations[p][lower] = cleanNode(itemVal)
			case slices.Contains(openAPIPathItemFields, itemKey.Value) || strings.HasPrefix(itemKey.Value, "x-"):
				if out.pathFields[p] == nil {
					out.pathFields[p] = map[string]*yaml.Node{}
				}
				out.pathFields[p][itemKey.Value] = cleanNode(itemVal)
			default:
				return nil, fmt.Errorf("line %d: unsupported path item key %q under %q", itemKey.Line, itemKey.Value, p)
			}
		}
	}

	if len(out.operations) == 0 {
		return nil, fmt.Errorf("no HTTP operations found under 'paths:'")
	}

	if componentsNode != nil {
		comps, err := extractComponents(componentsNode, origin)
		if err != nil {
			return nil, err
		}
		out.components = comps
	}

	return out, nil
}

func extractComponents(compNode *yaml.Node, owner string) (map[string]map[string]componentRecord, error) {
	if compNode.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: 'components' must be a mapping", compNode.Line)
	}
	result := map[string]map[string]componentRecord{}
	for i := 0; i+1 < len(compNode.Content); i += 2 {
		secKey, secVal := compNode.Content[i], compNode.Content[i+1]
		sec := secKey.Value
		if !slices.Contains(openAPIComponentSections, sec) {
			return nil, fmt.Errorf("line %d: unsupported components subsection %q", secKey.Line, sec)
		}
		if secVal.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("line %d: 'components.%s' must be a mapping", secVal.Line, sec)
		}
		result[sec] = map[string]componentRecord{}
		for j := 0; j+1 < len(secVal.Content); j += 2 {
			nameKey, itemVal := secVal.Content[j], secVal.Content[j+1]
			if strings.TrimSpace(nameKey.Value) == "" {
				return nil, fmt.Errorf("line %d: empty component name in components.%s", nameKey.Line, sec)
			}
			result[sec][nameKey.Value] = componentRecord{
				owner: owner,
				line:  nameKey.Line,
				node:  cleanNode(itemVal),
			}
		}
	}
	return result, nil
}

func parseYAMLMapping(raw []byte, origin string) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("empty YAML document in %s", origin)
		}
		return nil, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("line %d: multiple YAML documents are not allowed", extra.Line)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("YAML root must be a mapping")
	}
	resolved, err := resolveAliases(doc.Content[0], map[*yaml.Node]bool{})
	if err != nil {
		return nil, err
	}
	if err := checkUniqueMappingKeys(resolved); err != nil {
		return nil, err
	}
	return resolved, nil
}

func resolveAliases(n *yaml.Node, active map[*yaml.Node]bool) (*yaml.Node, error) {
	if n == nil {
		return nil, nil
	}
	if n.Kind == yaml.AliasNode {
		if n.Alias == nil {
			return nil, fmt.Errorf("line %d: unresolved YAML alias %q", n.Line, n.Value)
		}
		if active[n.Alias] {
			return nil, fmt.Errorf("line %d: cyclic YAML alias %q", n.Line, n.Value)
		}
		active[n.Alias] = true
		target, err := resolveAliases(n.Alias, active)
		delete(active, n.Alias)
		if err != nil {
			return nil, err
		}
		return target, nil
	}

	clone := *n
	clone.Anchor = ""
	clone.Alias = nil
	clone.HeadComment = ""
	clone.LineComment = ""
	clone.FootComment = ""

	if n.Kind == yaml.MappingNode {
		var explicit []*yaml.Node
		var merged []*yaml.Node
		explicitKeys := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Kind == yaml.ScalarNode && k.Value == "<<" {
				mergeEntries, err := expandMergeValue(v, active)
				if err != nil {
					return nil, err
				}
				merged = append(merged, mergeEntries...)
				continue
			}
			rk, err := resolveAliases(k, active)
			if err != nil {
				return nil, err
			}
			rv, err := resolveAliases(v, active)
			if err != nil {
				return nil, err
			}
			explicitKeys[rk.Value] = true
			explicit = append(explicit, rk, rv)
		}
		if len(merged) > 0 {
			seenMerged := map[string]bool{}
			var finalContent []*yaml.Node
			finalContent = append(finalContent, explicit...)
			for i := 0; i+1 < len(merged); i += 2 {
				mk, mv := merged[i], merged[i+1]
				if explicitKeys[mk.Value] || seenMerged[mk.Value] {
					continue
				}
				seenMerged[mk.Value] = true
				finalContent = append(finalContent, mk, mv)
			}
			clone.Content = finalContent
			return &clone, nil
		}
		clone.Content = explicit
		return &clone, nil
	}

	if len(n.Content) > 0 {
		clone.Content = make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			rc, err := resolveAliases(child, active)
			if err != nil {
				return nil, err
			}
			clone.Content[i] = rc
		}
	}
	return &clone, nil
}

func expandMergeValue(v *yaml.Node, active map[*yaml.Node]bool) ([]*yaml.Node, error) {
	rv, err := resolveAliases(v, active)
	if err != nil {
		return nil, err
	}
	switch rv.Kind {
	case yaml.MappingNode:
		return rv.Content, nil
	case yaml.SequenceNode:
		var out []*yaml.Node
		for _, elem := range rv.Content {
			if elem.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("line %d: YAML merge '<<' sequence element must be a mapping", elem.Line)
			}
			out = append(out, elem.Content...)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("line %d: YAML merge '<<' value must be a mapping or sequence of mappings", v.Line)
	}
}

func checkUniqueMappingKeys(n *yaml.Node) error {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]int{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if firstLine, dup := seen[k.Value]; dup {
				return fmt.Errorf("line %d: duplicate YAML mapping key %q (first defined at line %d)", k.Line, k.Value, firstLine)
			}
			seen[k.Value] = k.Line
			if err := checkUniqueMappingKeys(v); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range n.Content {
		if err := checkUniqueMappingKeys(child); err != nil {
			return err
		}
	}
	return nil
}

func cleanNode(n *yaml.Node) *yaml.Node {
	if n == nil {
		return nil
	}
	cp := *n
	cp.Anchor = ""
	cp.Alias = nil
	cp.HeadComment = ""
	cp.LineComment = ""
	cp.FootComment = ""
	if cp.Kind == yaml.MappingNode && cp.Style == yaml.FlowStyle && len(cp.Content) > 0 {
		cp.Style = 0
	}
	if len(n.Content) > 0 {
		cp.Content = make([]*yaml.Node, len(n.Content))
		for i, child := range n.Content {
			cp.Content[i] = cleanNode(child)
		}
	}
	return &cp
}

func plainScalar(val string) *yaml.Node {
	return &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: val,
	}
}

func mappingLookup(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func buildAssembledDocument(
	baseRoot *yaml.Node,
	components map[string]map[string]componentRecord,
	ops map[string]map[string]*yaml.Node,
	pathFields map[string]map[string]*yaml.Node,
) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode}

	compMap := buildComponentsNode(components)
	insertedComp := false

	for i := 0; i+1 < len(baseRoot.Content); i += 2 {
		k, v := baseRoot.Content[i], baseRoot.Content[i+1]
		switch k.Value {
		case "paths":
			continue
		case "components":
			if len(compMap.Content) > 0 {
				root.Content = append(root.Content, plainScalar("components"), compMap)
				insertedComp = true
			}
		default:
			root.Content = append(root.Content, plainScalar(k.Value), cleanNode(v))
		}
	}
	if !insertedComp && len(compMap.Content) > 0 {
		root.Content = append(root.Content, plainScalar("components"), compMap)
	}

	pathsNode := &yaml.Node{Kind: yaml.MappingNode}
	allPathsSet := map[string]bool{}
	for p := range ops {
		allPathsSet[p] = true
	}
	for p := range pathFields {
		allPathsSet[p] = true
	}
	sortedPaths := make([]string, 0, len(allPathsSet))
	for p := range allPathsSet {
		sortedPaths = append(sortedPaths, p)
	}
	slices.Sort(sortedPaths)

	for _, p := range sortedPaths {
		itemMap := &yaml.Node{Kind: yaml.MappingNode}
		if fields := pathFields[p]; len(fields) > 0 {
			for _, f := range openAPIPathItemFields {
				if fv, ok := fields[f]; ok {
					itemMap.Content = append(itemMap.Content, plainScalar(f), fv)
				}
			}
			var xKeys []string
			for k := range fields {
				if strings.HasPrefix(k, "x-") {
					xKeys = append(xKeys, k)
				}
			}
			slices.Sort(xKeys)
			for _, k := range xKeys {
				itemMap.Content = append(itemMap.Content, plainScalar(k), fields[k])
			}
		}
		if methods := ops[p]; len(methods) > 0 {
			for _, m := range openAPIMethodOrder {
				if opNode, ok := methods[m]; ok {
					itemMap.Content = append(itemMap.Content, plainScalar(m), opNode)
				}
			}
		}
		pathsNode.Content = append(pathsNode.Content, plainScalar(p), itemMap)
	}

	root.Content = append(root.Content, plainScalar("paths"), pathsNode)
	return root
}

func buildComponentsNode(components map[string]map[string]componentRecord) *yaml.Node {
	compMap := &yaml.Node{Kind: yaml.MappingNode}
	for _, sec := range openAPIComponentSections {
		items := components[sec]
		if len(items) == 0 {
			continue
		}
		names := make([]string, 0, len(items))
		for name := range items {
			names = append(names, name)
		}
		slices.Sort(names)
		secMap := &yaml.Node{Kind: yaml.MappingNode}
		for _, name := range names {
			secMap.Content = append(secMap.Content, plainScalar(name), items[name].node)
		}
		compMap.Content = append(compMap.Content, plainScalar(sec), secMap)
	}
	return compMap
}

func yamlNodesEqual(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case yaml.ScalarNode:
		return a.ShortTag() == b.ShortTag() && a.Value == b.Value
	case yaml.SequenceNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		for i := range a.Content {
			if !yamlNodesEqual(a.Content[i], b.Content[i]) {
				return false
			}
		}
		return true
	case yaml.MappingNode:
		if len(a.Content) != len(b.Content) {
			return false
		}
		aMap := make(map[string]*yaml.Node, len(a.Content)/2)
		for i := 0; i+1 < len(a.Content); i += 2 {
			aMap[a.Content[i].Value] = a.Content[i+1]
		}
		for i := 0; i+1 < len(b.Content); i += 2 {
			av, ok := aMap[b.Content[i].Value]
			if !ok || !yamlNodesEqual(av, b.Content[i+1]) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func validateLocalRefs(root *yaml.Node) []string {
	var errs []string
	var walk func(node *yaml.Node, trail string)
	walk = func(node *yaml.Node, trail string) {
		if node == nil {
			return
		}
		switch node.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				k, v := node.Content[i], node.Content[i+1]
				nextTrail := trail + "/" + k.Value
				if k.Value == "$ref" {
					if v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) == "" {
						errs = append(errs, fmt.Sprintf("%s: $ref must be a non-empty string scalar", nextTrail))
						continue
					}
					if strings.HasPrefix(v.Value, "#") {
						if !resolveJSONPointer(root, v.Value) {
							errs = append(errs, fmt.Sprintf("%s: broken local $ref %q (target does not exist)", nextTrail, v.Value))
						}
					}
					continue
				}
				walk(v, nextTrail)
			}
		case yaml.SequenceNode:
			for idx, elem := range node.Content {
				walk(elem, fmt.Sprintf("%s[%d]", trail, idx))
			}
		}
	}
	walk(root, "#")
	return errs
}

func resolveJSONPointer(root *yaml.Node, ref string) bool {
	if ref == "#" {
		return root != nil
	}
	if !strings.HasPrefix(ref, "#/") {
		return false
	}
	cur := root
	for _, rawToken := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		unescaped, err := url.PathUnescape(rawToken)
		if err != nil {
			return false
		}
		token := strings.ReplaceAll(strings.ReplaceAll(unescaped, "~1", "/"), "~0", "~")
		if cur == nil {
			return false
		}
		switch cur.Kind {
		case yaml.MappingNode:
			cur = mappingLookup(cur, token)
		case yaml.SequenceNode:
			idx, err := strconv.Atoi(token)
			if err != nil || idx < 0 || idx >= len(cur.Content) {
				return false
			}
			cur = cur.Content[idx]
		default:
			return false
		}
	}
	return cur != nil
}

func encodeYAMLDocument(root *yaml.Node) (string, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	doc := &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{root},
	}
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}
