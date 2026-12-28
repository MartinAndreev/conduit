/** Token classes, and the TextMate scopes that get them. A longer scope wins over a shorter one. The same list is in docs/plugins/languages.md. */
export const TOKEN_CLASSES: Array<{ name: string; scopes: string[] }> = [
  { name: 'comment', scopes: ['comment', 'punctuation.definition.comment'] },
  { name: 'keyword', scopes: ['keyword', 'storage', 'keyword.operator.word', 'variable.language'] },
  { name: 'operator', scopes: ['keyword.operator', 'punctuation.separator.key-value'] },
  {
    name: 'string',
    scopes: ['string', 'punctuation.definition.string', 'markup.inline.raw', 'markup.raw', 'markup.inserted'],
  },
  { name: 'escape', scopes: ['constant.character.escape', 'string.regexp', 'constant.other.symbol'] },
  { name: 'constant', scopes: ['constant', 'support.constant', 'entity.other.attribute-name', 'keyword.other.unit'] },
  { name: 'function', scopes: ['entity.name.function', 'support.function', 'markup.underline.link'] },
  {
    name: 'type',
    scopes: ['entity.name.type', 'entity.name.class', 'entity.name.namespace', 'entity.other.inherited-class', 'support.type', 'support.class'],
  },
  {
    name: 'property',
    scopes: ['variable.other.property', 'variable.other.member', 'support.type.property-name', 'meta.object-literal.key', 'entity.name.tag', 'markup.deleted'],
  },
  { name: 'heading', scopes: ['markup.heading', 'entity.name.section'] },
  { name: 'strong', scopes: ['markup.bold'] },
  { name: 'emphasis', scopes: ['markup.italic'] },
  { name: 'invalid', scopes: ['invalid'] },
  // Code inside a string, like `${name}`, must not look like the string.
  { name: 'text', scopes: ['meta.embedded', 'meta.template.expression', 'meta.interpolation', 'string source'] },
];

export function tokenClassName(name: string): string {
  return `cm-tm-${name}`;
}
