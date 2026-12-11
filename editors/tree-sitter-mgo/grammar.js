/**
 * @file Tree-sitter grammar for .mgo, the Go superset of marmot
 * @license MIT
 *
 * The grammar extends tree-sitter-go. A .mgo file is a Go file plus:
 *
 *   call?                         try_expression: return the error of call
 *   enum Color { Red, Green }     enum_declaration (plain or with payloads)
 *   match s { case Circle{R: r}: } match_statement
 *   import z "c:zlib.h?pkg-config=zlib"   c_import_path in an import_spec
 *   kernel func f(t gpu.Thread) { }      kernel_declaration
 *   shared var tile [256]float32         shared_var_declaration
 *   go for i := range n { }              go_for_statement
 *
 * enum, match, kernel and shared are contextual keywords: as in the
 * compiler, a Go file that uses them as names keeps its meaning. The parser
 * reads them as keywords where a declaration or statement can start, and as
 * identifiers in expressions, like new and make in tree-sitter-go.
 */

/// <reference types="tree-sitter-cli/dsl" />
// @ts-check

const go = require('tree-sitter-go/grammar');

// PREC.primary of tree-sitter-go.
const PRIMARY = 7;

module.exports = grammar(go, {
  name: 'mgo',

  // match(x), match[i] = 1 and match <- v are Go statements: the parser
  // tries both readings of match at the start of a statement and keeps
  // the one that parses.
  conflicts: ($, original) => original.concat([
    [$._expression, $.match_statement],
  ]),

  rules: {
    _top_level_declaration: ($, original) => choice(
      original,
      $.enum_declaration,
      $.kernel_declaration,
    ),

    _statement: ($, original) => choice(
      original,
      $.match_statement,
      $.shared_var_declaration,
      $.go_for_statement,
    ),

    _expression: ($, original) => choice(
      original,
      $.try_expression,
      alias(choice('enum', 'match', 'shared'), $.identifier),
    ),

    // kernel func: a function that runs once for each GPU thread. Only a
    // declaration can start with kernel, so it needs no identifier alias.
    kernel_declaration: $ => seq(
      'kernel',
      field('function', $.function_declaration),
    ),

    // shared var NAME TYPE in a kernel's body: an array that the threads
    // of a block share. The compiler checks the form (one variable, an
    // array type, no value); the grammar takes any var declaration.
    shared_var_declaration: $ => seq(
      'shared',
      field('declaration', $.var_declaration),
    ),

    // go for: a data-parallel loop. The compiler takes only
    // go for i := range x (M0420); the grammar takes any for statement.
    go_for_statement: $ => seq(
      'go',
      field('loop', $.for_statement),
    ),

    // call? ends a statement in the compiler (M0400 otherwise). The
    // grammar accepts it on any expression, so an editor still shows the
    // tree of a wrong program.
    try_expression: $ => prec(PRIMARY, seq(
      field('operand', $._expression),
      '?',
    )),

    enum_declaration: $ => seq(
      'enum',
      field('name', alias($.identifier, $.type_identifier)),
      field('type_parameters', optional($.type_parameter_list)),
      field('body', $.enum_variant_list),
    ),

    enum_variant_list: $ => seq(
      '{',
      repeat(seq($.enum_variant, optional(choice(',', ';')))),
      '}',
    ),

    enum_variant: $ => seq(
      field('name', alias($.identifier, $.type_identifier)),
      field('fields', optional($.field_declaration_list)),
    ),

    match_statement: $ => seq(
      'match',
      field('value', $._expression),
      '{',
      repeat(choice($.match_case, $.default_case)),
      '}',
    ),

    match_case: $ => seq(
      'case',
      field('pattern', $.expression_list),
      ':',
      optional($.statement_list),
    ),

    import_spec: ($, original) => choice(
      original,
      seq(
        optional(field('name', choice($.dot, $.blank_identifier, alias($.identifier, $.package_identifier)))),
        field('path', $.c_import_path),
      ),
    ),

    // "c:HEADER?OPTIONS": a C header imported through cgo.
    c_import_path: $ => seq(
      '"c:',
      field('header', alias(token.immediate(/[^"?\n]+/), $.c_header)),
      optional(seq(
        token.immediate('?'),
        field('options', alias(token.immediate(/[^"\n]*/), $.c_options)),
      )),
      token.immediate('"'),
    ),
  },
});
