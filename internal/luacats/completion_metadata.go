package luacats

// TagDefinition describes one supported LuaCATS annotation tag for completion
// and documentation queries.
type TagDefinition struct {
	Name        string // without '@'
	Syntax      string
	Summary     string
	AcceptsArgs bool
}

var supportedTagDefinitions = []TagDefinition{
	{
		Name: "class", Syntax: "@class Name<T[: Constraint]>[: Parent]", AcceptsArgs: true,
		Summary: "Declare or extend a closed structural class.",
	},
	{
		Name: "field", Syntax: "@field name? type", AcceptsArgs: true,
		Summary: "Declare a field or indexer for the class or enum in this doc block.",
	},
	{
		Name: "type", Syntax: "@type type", AcceptsArgs: true,
		Summary: "Set an explicit type for the following declaration or expression.",
	},
	{
		Name: "alias", Syntax: "@alias Name type", AcceptsArgs: true,
		Summary: "Declare a named type alias.",
	},
	{
		Name: "enum", Syntax: "@enum Name [type]", AcceptsArgs: true,
		Summary: "Declare an enum type from a constant-keyed table.",
	},
	{
		Name: "param", Syntax: "@param name? type", AcceptsArgs: true,
		Summary: "Annotate a function parameter's type.",
	},
	{
		Name: "vararg", Syntax: "@vararg type", AcceptsArgs: true,
		Summary: "Annotate the element type of a function's variadic parameter.",
	},
	{
		Name: "return", Syntax: "@return [...] type", AcceptsArgs: true,
		Summary: "Annotate a function return value.",
	},
	{
		Name: "overload", Syntax: "@overload fun(params): returns", AcceptsArgs: true,
		Summary: "Declare an additional call signature for a function.",
	},
	{
		Name: "generic", Syntax: "@generic T[: Constraint][, U[: Constraint]]", AcceptsArgs: true,
		Summary: "Declare one or more generic type parameters with optional constraints.",
	},
	{
		Name: "cast", Syntax: "@cast name type", AcceptsArgs: true,
		Summary: "Treat an in-scope value as the given type from this point onward.",
	},
	{
		Name: "deprecated", Syntax: "@deprecated [message]", AcceptsArgs: true,
		Summary: "Mark a declaration as deprecated for hover, completion, and diagnostics.",
	},
	{
		Name: "meta", Syntax: "@meta", AcceptsArgs: false,
		Summary: "Mark a meta stub file.",
	},
	{
		Name: "diagnostic", Syntax: "@diagnostic directive: codes", AcceptsArgs: true,
		Summary: "Disable or enable type/lint diagnostics by code or region.",
	},
}

// SupportedTags returns the supported LuaCATS tags in canonical order.
func SupportedTags() []TagDefinition {
	return append([]TagDefinition(nil), supportedTagDefinitions...)
}
