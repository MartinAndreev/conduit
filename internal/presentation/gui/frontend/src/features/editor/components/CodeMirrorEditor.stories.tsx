import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react';
import { CodeMirrorEditor } from './CodeMirrorEditor';

const sampleGo = `package main

import "fmt"

func greet(name string) string {
	return "Hello, " + name
}

func main() {
	fmt.Println(greet("Conduit"))
	_ = undefinedSymbol
}
`;

const meta: Meta<typeof CodeMirrorEditor> = {
  title: 'Features / Editor / CodeMirrorEditor',
  component: CodeMirrorEditor,
  tags: ['autodocs'],
};

export default meta;
type Story = StoryObj<typeof CodeMirrorEditor>;

export const GoWithLSPDiagnostics: Story = {
  render: () => {
    const [val, setVal] = useState(sampleGo);
    return (
      <div className="h-[420px] border border-border rounded-lg overflow-hidden">
        <CodeMirrorEditor
          filePath="cmd/conduit/main.go"
          language="go"
          value={val}
          wordWrap
          diagnostics={[
            {
              range: { start: { line: 10, character: 5 }, end: { line: 10, character: 20 } },
              severity: 1,
              source: 'compiler',
              message: 'undefined: undefinedSymbol',
            },
          ]}
          onChange={setVal}
          onSave={() => {}}
          onComplete={async () => [
            {
              label: 'Println',
              kind: 3,
              detail: 'func(a ...any) (n int, err error)',
              documentation:
                'Println formats using the default formats for its operands and writes to standard output.\nSpaces are always added between operands and a newline is appended.',
            },
            {
              label: 'Printf',
              kind: 3,
              detail: 'func(format string, a ...any) (n int, err error)',
              documentation:
                'Printf formats according to a format specifier and writes to standard output.',
            },
          ]}
          onHover={async () => ({
            contents:
              '```go\nfunc Println(a ...any) (n int, err error)\n```\n\n---\n\nPrintln formats using the default formats for its operands and writes to standard output.\n\n---\n\n[`fmt.Println` on pkg.go.dev](https://pkg.go.dev/fmt#Println)',
          })}
          onSignatureHelp={async () => ({
            label: 'Println(a ...any) (n int, err error)',
            documentation:
              'Println formats using the default formats for its operands and writes to standard output. Spaces are always added between operands and a newline is appended.',
            active_parameter: 0,
            parameters: [
              {
                label: 'a ...any',
                documentation: 'Operands to format and print to standard output.',
              },
            ],
          })}
        />
      </div>
    );
  },
};
