// Lint rules of our own for what guidelines 2.1 and 4.3 ask of every file: a header, a doc comment
// on everything that is exported, and the length of a line.

import type { ESLint, Rule } from "eslint";

const LONGEST_LINE = 120;

/** What others see of an exported class: everything but its constructor and its private parts. */
const VISIBLE_MEMBERS =
  "ExportNamedDeclaration > ClassDeclaration > ClassBody" +
  " > :matches(MethodDefinition, PropertyDefinition)" +
  ":not([kind='constructor'], [accessibility='private'], [override=true])" +
  ":not([key.type='PrivateIdentifier'])";

const header: Rule.RuleModule = {
  meta: {
    type: "suggestion",
    schema: [],
    messages: { missing: "The file does not start with a comment that says what it is for." },
  },
  create: (context) => ({
    Program(node) {
      const text = context.sourceCode.text.replace(/^#!.*\n/, "");
      if (!/^\s*\/[/*]/.test(text)) {
        context.report({ node, messageId: "missing" });
      }
    },
  }),
};

const documented: Rule.RuleModule = {
  meta: {
    type: "suggestion",
    schema: [],
    messages: { missing: "What others use needs a doc comment (/** ... */)." },
  },
  create(context) {
    const check = (node: Rule.Node): void => {
      const comment = context.sourceCode.getCommentsBefore(node).at(-1);
      if (comment?.type !== "Block" || !comment.value.startsWith("*")) {
        context.report({ node, messageId: "missing" });
      }
    };
    return { "ExportNamedDeclaration[declaration]": check, [VISIBLE_MEMBERS]: check };
  },
};

const lineLength: Rule.RuleModule = {
  meta: {
    type: "layout",
    schema: [],
    messages: { long: `The line has {{length}} characters, more than ${String(LONGEST_LINE)}.` },
  },
  create: (context) => ({
    Program() {
      for (const [index, line] of context.sourceCode.lines.entries()) {
        if (line.length > LONGEST_LINE) {
          const loc = { line: index + 1, column: LONGEST_LINE };
          context.report({ loc, messageId: "long", data: { length: String(line.length) } });
        }
      }
    },
  }),
};

/** The rules as a plugin for eslint.config.js. */
export const documentation: ESLint.Plugin = {
  rules: { documented, header, "line-length": lineLength },
};
