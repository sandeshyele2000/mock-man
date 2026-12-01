// Created by Sandesh
import Editor, { loader } from "@monaco-editor/react";
import * as monaco from "monaco-editor";
import editorWorker from "../../node_modules/monaco-editor/esm/vs/editor/editor.worker.js?worker";
import tsWorker from "../../node_modules/monaco-editor/esm/vs/language/typescript/ts.worker.js?worker";

const { typescript } = monaco;

type Props = {
  value: string;
  onChange: (value: string) => void;
  theme: "light" | "dark";
  ariaLabel?: string;
};

const runtimeTypes = `
type MockmanRequest = {
  feature: string;
  method: string;
  path: string;
  scenario: string;
  query: Record<string, string[]>;
  headers: Record<string, string[]>;
  body: any;
};
type MockmanResponseOption = MockmanHttpResponse & { id: string; name: string };
type MockmanHttpResponse = {
  status: number;
  headers?: Record<string, string>;
  body: any;
  delayMs?: number;
};
type MockmanResult =
  | MockmanHttpResponse
  | { responseId: string }
  | { response: MockmanHttpResponse };
interface MockmanMoment {
  format(pattern?: string): string;
  isValid(): boolean;
  isBefore(value?: string | number | Date | MockmanMoment, unit?: string): boolean;
  isAfter(value?: string | number | Date | MockmanMoment, unit?: string): boolean;
  isSame(value?: string | number | Date | MockmanMoment, unit?: string): boolean;
  isBetween(start: string | number | Date | MockmanMoment, end: string | number | Date | MockmanMoment, unit?: string, inclusivity?: string): boolean;
  add(amount: number, unit: string): MockmanMoment;
  subtract(amount: number, unit: string): MockmanMoment;
  diff(value: string | number | Date | MockmanMoment, unit?: string, asFloat?: boolean): number;
  startOf(unit: string): MockmanMoment;
  endOf(unit: string): MockmanMoment;
  utc(): MockmanMoment;
  local(): MockmanMoment;
  toDate(): Date;
  valueOf(): number;
}
interface MockmanMomentFactory {
  (value?: string | number | Date | null | MockmanMoment): MockmanMoment;
  utc(value?: string | number | Date | null): MockmanMoment;
  unix(seconds: number): MockmanMoment;
}
interface MockmanLodash {
  get<T = any>(object: unknown, path: string | number | Array<string | number>, defaultValue?: T): T;
  find<T>(collection: readonly T[], predicate: ((value: T) => unknown) | Partial<T>): T | undefined;
  filter<T>(collection: readonly T[], predicate: ((value: T) => unknown) | Partial<T>): T[];
  map<T, R>(collection: readonly T[], iteratee: (value: T, index: number) => R): R[];
  forEach<T>(collection: readonly T[], iteratee: (value: T, index: number) => unknown): readonly T[];
  sortBy<T>(collection: readonly T[], iteratee?: keyof T | ((value: T) => unknown)): T[];
  groupBy<T>(collection: readonly T[], iteratee: keyof T | ((value: T) => unknown)): Record<string, T[]>;
  keyBy<T>(collection: readonly T[], iteratee: keyof T | ((value: T) => unknown)): Record<string, T>;
  pick<T extends object, K extends keyof T>(object: T, ...keys: K[]): Pick<T, K>;
  omit<T extends object, K extends keyof T>(object: T, ...keys: K[]): Omit<T, K>;
  has(object: unknown, path: string | number | Array<string | number>): boolean;
  includes(collection: unknown, value: unknown): boolean;
  isEmpty(value: unknown): boolean;
  isEqual(value: unknown, other: unknown): boolean;
  toNumber(value: unknown): number;
  trim(value: string): string;
  camelCase(value: string): string;
  startCase(value: string): string;
}
type MockmanRequestContext = Readonly<{
 projectId: string;
 featureId: string;
 mockmanUri: string;
 originalUrl: string;
 apiPath: string;
 session: string;
}>;
declare const requestContext: MockmanRequestContext;
declare const request: MockmanRequest;
/** Current response; available in response interceptors only. */
declare const response: MockmanHttpResponse;
declare const responses: MockmanResponseOption[];
declare function getResponseById(id: string): MockmanResponseOption;
declare const attempt: number;
declare const session: string;
declare const environment: string;
declare const input: {
  requestContext: MockmanRequestContext;
  request: MockmanRequest;
  responses: MockmanResponseOption[];
  attempt: number;
  session: string;
  environment: string;
};
declare const _: MockmanLodash;
declare const moment: MockmanMomentFactory;
`;

loader.config({ monaco });

const workerGlobal = globalThis as typeof globalThis & {
  MonacoEnvironment?: {
    getWorker: (_moduleId: string, label: string) => Worker;
  };
};
workerGlobal.MonacoEnvironment = {
  getWorker: (_moduleId, label) =>
    label === "javascript" || label === "typescript"
      ? new tsWorker()
      : new editorWorker(),
};

let runtimeTypesRegistered = false;

function configureJavaScript() {
  monaco.editor.defineTheme("mockman-dark", {
    base: "vs-dark",
    inherit: true,
    rules: [
      { token: "comment", foreground: "9AA7BE" },
      { token: "keyword", foreground: "A5B4FC" },
      { token: "string", foreground: "92D8B4" },
      { token: "number", foreground: "EFC58C" },
    ],
    colors: {
      "editor.background": "#14171F",
      "editor.foreground": "#EDF0F7",
      "editorLineNumber.foreground": "#9AA7BE",
      "editorLineNumber.activeForeground": "#A5B4FC",
      "editorCursor.foreground": "#A5B4FC",
      "editor.selectionBackground": "#373F69",
      "editor.lineHighlightBackground": "#222633",
      "editorWidget.background": "#222633",
      "editorWidget.border": "#4C566E",
      "editorSuggestWidget.background": "#222633",
      "editorSuggestWidget.foreground": "#EDF0F7",
      "editorSuggestWidget.selectedBackground": "#282D4B",
      focusBorder: "#9AA7BE",
    },
  });
  const defaults = typescript.javascriptDefaults;
  defaults.setCompilerOptions({
    allowNonTsExtensions: true,
    checkJs: true,
    // Treat snippets as separate modules so local variables in simultaneous
    // editors don't conflict with each other or ambient runtime declarations.
    module: typescript.ModuleKind.ESNext,
    moduleDetection: 3, // TypeScript ModuleDetectionKind.Force
    lib: ["es2020"],
    noEmit: true,
    strict: true,
    target: typescript.ScriptTarget.ES2020,
  });
  defaults.setDiagnosticsOptions({
    noSyntaxValidation: false,
    noSemanticValidation: false,
    // The backend wraps snippets in a function, so top-level return is valid.
    diagnosticCodesToIgnore: [1108],
  });
  if (!runtimeTypesRegistered) {
    defaults.addExtraLib(runtimeTypes, "file:///mockman/runtime.d.ts");
    runtimeTypesRegistered = true;
  }
}

export function JavaScriptCodeEditor({
  value,
  onChange,
  theme,
  ariaLabel = "JavaScript code",
}: Props) {
  return (
    <div className="javascript-editor">
      <Editor
        height="300px"
        language="javascript"
        theme={theme === "dark" ? "mockman-dark" : "vs"}
        value={value}
        beforeMount={configureJavaScript}
        onChange={(nextValue) => onChange(nextValue ?? "")}
        loading={
          <div className="javascript-editor-loading">Loading editor…</div>
        }
        options={{
          ariaLabel,
          automaticLayout: true,
          fontFamily: '"SFMono-Regular", Consolas, monospace',
          fontSize: 12,
          minimap: { enabled: false },
          quickSuggestions: true,
          scrollBeyondLastLine: false,
          suggestOnTriggerCharacters: true,
          tabSize: 2,
          wordWrap: "on",
        }}
      />
    </div>
  );
}
