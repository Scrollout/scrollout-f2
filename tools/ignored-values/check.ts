// Finds each call whose result nobody uses, in TypeScript and JavaScript: node check.ts <folder with a tsconfig.json> ...
// "void" before the call, and an assignment, are the ways to discard a result. Go has the same check: checks/ignoredvalues of scrollout-f2-shared.
// Oxlint does this only for promises. It also reports each unused operator, e.g. "isOn && call()".

import { relative, resolve } from "node:path";
import {
  type Expression,
  isAsExpression,
  isAwaitExpression,
  isCallExpression,
  isExpressionStatement,
  isForStatement,
  isNewExpression,
  isNonNullExpression,
  isParenthesizedExpression,
  isSatisfiesExpression,
  isTaggedTemplateExpression,
  isVoidExpression,
  type Node,
  type SourceFile,
} from "typescript/ast";
import { API, type Checker, type Program, type Type, TypeFlags } from "typescript/sync";

interface Fault {
  readonly node: Node;
  readonly text: string;
}

/** The expressions of a node whose value nobody can use. */
function unusedOf(node: Node): readonly (Node | undefined)[] {
  if (isExpressionStatement(node)) {
    return [node.expression];
  }
  return isForStatement(node) ? [node.initializer, node.incrementor] : [];
}

/** Gives true if this expression has the value of its inner expression. */
function isWrapper(node: Node): node is Node & { readonly expression: Expression } {
  return isParenthesizedExpression(node) || isAwaitExpression(node) || isAsExpression(node)
    || isNonNullExpression(node) || isSatisfiesExpression(node);
}

function callOf(node: Node | undefined): Node | undefined {
  let inner = node;
  while (inner !== undefined && isWrapper(inner)) {
    inner = inner.expression;
  }
  const isCall = inner !== undefined && (isCallExpression(inner) || isNewExpression(inner) || isTaggedTemplateExpression(inner));
  return isCall ? inner : undefined;
}

/** Gives true for the type of a call without a result. */
function isEmpty(type: Type): boolean {
  // oxlint-disable-next-line no-bitwise -- the compiler gives its flags in this form.
  const empty = TypeFlags.Void | TypeFlags.Undefined | TypeFlags.Never;
  const parts = type.isUnionType() ? type.getTypes() : [type];
  // oxlint-disable-next-line no-bitwise -- the compiler gives its flags in this form.
  return parts.every((part) => (part.flags & empty) !== 0);
}

/** What is wrong with this node, and at which place. */
function faultsOf(checker: Checker, node: Node): Fault[] {
  if (isVoidExpression(node)) {
    // Before a promise without a result, "void" says that nobody waits for it.
    return isEmpty(checker.getTypeAtLocation(node.expression)) ? [{ node, text: "this value is always empty: remove void" }] : [];
  }
  return unusedOf(node).flatMap((unused) => {
    const call = callOf(unused);
    if (call === undefined) {
      return [];
    }
    const type = checker.getTypeAtLocation(call);
    // Without "await", Oxlint reports the promise itself.
    return isEmpty(checker.getAwaitedType(type) ?? type) ? [] : [{ node: call, text: "the result of this call is ignored: use it, or write void before the call" }];
  });
}

function reportsOf(checker: Checker, file: SourceFile): string[] {
  const reports: string[] = [];
  function visit(node: Node): void {
    for (const fault of faultsOf(checker, node)) {
      const { line, character } = file.getLineAndCharacterOfPosition(fault.node.getStart(file));
      void reports.push(`${relative(process.cwd(), file.fileName)}:${line + 1}:${character + 1}: ${fault.text}`);
    }
    node.forEachChild(visit);
  }
  visit(file);
  return reports;
}

/** The files that the tsconfig.json of this project names, without its packages. */
function filesOf(program: Program): SourceFile[] {
  return program.getRootFileNames().map((name) => {
    const file = program.getSourceFile(name);
    if (file === undefined) {
      throw new Error(`${name} is not in the program`);
    }
    return file;
  });
}

function checkProject(api: API, folder: string): string[] {
  const snapshot = api.createSnapshot({ openProjects: [resolve(folder, "tsconfig.json")] });
  try {
    const [project] = snapshot.getProjects();
    const files = project === undefined ? [] : filesOf(project.program);
    if (project === undefined || files.length === 0) {
      return [`${folder}: no file to check`];
    }
    return files.flatMap((file) => reportsOf(project.checker, file));
  } finally {
    snapshot[Symbol.dispose]();
  }
}

function main(folders: readonly string[]): string[] {
  if (folders.length === 0) {
    return ["no project to check"];
  }
  const api = new API();
  try {
    return folders.flatMap((folder) => checkProject(api, folder));
  } finally {
    api[Symbol.dispose]();
  }
}

const reports = main(process.argv.slice(2));
for (const report of reports) {
  console.error(report);
}
process.exitCode = reports.length === 0 ? 0 : 1;
