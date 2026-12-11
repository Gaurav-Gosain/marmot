; inherits: go

"enum" @keyword.type

"match" @keyword.conditional

; kernel func and shared var. go of go for is a Go keyword, which the Go
; queries color.
[
  "kernel"
  "shared"
] @keyword.modifier

(try_expression
  "?" @keyword.exception)

(enum_declaration
  name: (type_identifier) @type.definition)

; A variant with fields is a type. A variant without fields is a constant
; of a plain enum, or a type without fields of a union enum.
(enum_variant
  name: (type_identifier) @type
  fields: (field_declaration_list))

(enum_variant
  name: (type_identifier) @constant
  !fields)

(c_import_path) @string

(c_import_path
  "\"c:" @string.special)

(c_header) @string.special.path

(c_options) @string.special
