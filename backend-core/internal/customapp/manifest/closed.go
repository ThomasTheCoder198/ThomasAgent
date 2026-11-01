package manifest

import (
	"slices"
	"strconv"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/scopekey"
)

// Subschema-bearing keywords by shape. The walk visits every one, because an open object hidden under any of
// them would let the model send fields the author never declared.
var (
	mapKeywords    = []string{keyProperties, keyPatternMap, "$defs", "definitions", "dependentSchemas"}
	arrayKeywords  = []string{"prefixItems", "anyOf", "oneOf", "allOf"}
	singleKeywords = []string{
		"items", keyAdditionalMap, "not", "if", "then", "else", "contains",
		"unevaluatedItems", "unevaluatedProperties", "propertyNames", "contentSchema", "additionalItems",
	}
)

type fieldPair = [2]string

// schemaChecker applies the extra rules of R14 to one inputSchema.
type schemaChecker struct {
	fields  []fieldPair
	tooDeep bool
}

func (c *schemaChecker) add(path, code string) { c.fields = append(c.fields, fieldPair{path, code}) }

// checkInputSchema returns the field errors of one tool's inputSchema; path is "tools/<i>/inputSchema".
func checkInputSchema(path string, schema map[string]any) []fieldPair {
	c := &schemaChecker{}
	if schema[keyType] != schemaTypeObject {
		c.add(path, errors.FieldCodeInvalid)
	}
	c.walk(path, schema, 1)
	if c.tooDeep {
		c.add(path, errors.FieldCodeTooDeep)
	}
	return c.fields
}

func (c *schemaChecker) walk(path string, node map[string]any, depth int) {
	if depth > maxSchemaDepth {
		c.tooDeep = true
		return
	}
	c.checkKeywords(path, node)
	for _, keyword := range mapKeywords {
		children, _ := node[keyword].(map[string]any)
		for name, child := range children {
			if keyword == keyProperties && scopekey.Is(name) {
				c.add(join(path, keyword, name), errors.FieldCodeScopeKey)
			}
			c.walkChild(join(path, keyword, name), child, depth)
		}
	}
	for _, keyword := range arrayKeywords {
		children, _ := node[keyword].([]any)
		for i, child := range children {
			c.walkChild(join(path, keyword, strconv.Itoa(i)), child, depth)
		}
	}
	for _, keyword := range singleKeywords {
		c.walkChild(join(path, keyword), node[keyword], depth)
	}
}

func (c *schemaChecker) walkChild(path string, child any, depth int) {
	if sub, ok := child.(map[string]any); ok {
		c.walk(path, sub, depth+1)
	}
}

func (c *schemaChecker) checkKeywords(path string, node map[string]any) {
	if _, present := node[keyID]; present {
		c.add(join(path, keyID), errors.FieldCodeRemoteRef)
	}
	if value, present := node[keySchema]; present && value != schema2020URI {
		c.add(join(path, keySchema), errors.FieldCodeRemoteRef)
	}
	for _, keyword := range []string{keyRef, keyDynamicRef} {
		value, present := node[keyword]
		if !present {
			continue
		}
		ref, isString := value.(string)
		switch {
		case !isString:
			c.add(join(path, keyword), errors.FieldCodeInvalid)
		case !strings.HasPrefix(ref, localRefPrefix):
			c.add(join(path, keyword), errors.FieldCodeRemoteRef)
		}
	}
	if isOpenSchema(node) {
		c.add(path, errors.FieldCodeNotClosed)
	}
}

func isOpenSchema(node map[string]any) bool {
	_, hasPatterns := node[keyPatternMap]
	additional, hasAdditional := node[keyAdditionalMap]
	// Patterns admit undeclared keys even when additionalProperties is false.
	return hasPatterns || (isObjectSchema(node) || hasAdditional) && additional != false
}

// isObjectSchema: type object (or a type list containing object), or no type but properties.
func isObjectSchema(node map[string]any) bool {
	switch declared := node[keyType].(type) {
	case string:
		return declared == schemaTypeObject
	case []any:
		return slices.Contains(declared, any(schemaTypeObject))
	case nil:
		_, hasProperties := node[keyProperties]
		return hasProperties
	}
	return false
}

func join(parts ...string) string { return strings.Join(parts, pathSeparator) }
