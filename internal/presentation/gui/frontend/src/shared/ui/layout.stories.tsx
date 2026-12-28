import type { Meta, StoryObj } from '@storybook/react';
import { Code } from './code';
import { Collapsible } from './collapsible';
import { Grid, Row, Stack } from './layout';
import { Link } from './link';
import { Progress, Separator } from './primitives';
import { Heading, Text } from './text';

const meta: Meta = { title: 'UI Kit / Layout and text', tags: ['autodocs'] };
export default meta;

const Box = ({ children }: { children: string }) => (
  <div className="rounded-md border border-border bg-card px-2 py-1 text-xs">{children}</div>
);

export const Layout: StoryObj = {
  render: () => (
    <Stack gap="lg" className="w-[32rem] p-6">
      <Row justify="between">
        <Box>start</Box>
        <Box>end</Box>
      </Row>
      <Row gap="xs" wrap>
        {Array.from({ length: 14 }, (_, i) => (
          <Box key={i}>{`wrapped ${i + 1}`}</Box>
        ))}
      </Row>
      <Separator />
      <Grid columns={3}>
        <Box>one</Box>
        <Box>two</Box>
        <Box>three</Box>
      </Grid>
      <Grid columns="auto" gap="xs">
        <Box>auto</Box>
        <Box>columns</Box>
      </Grid>
      <Row align="stretch">
        <Box>left</Box>
        <Separator orientation="vertical" className="h-auto" />
        <Box>right</Box>
      </Row>
    </Stack>
  ),
};

export const TextAndHeadings: StoryObj = {
  render: () => (
    <Stack className="w-96 p-6">
      <Heading level={1}>Heading 1</Heading>
      <Heading level={2}>Heading 2</Heading>
      <Heading level={3}>Heading 3</Heading>
      <Heading level={4}>Heading 4</Heading>
      {(['default', 'muted', 'accent', 'success', 'warning', 'danger'] as const).map((tone) => (
        <Text key={tone} tone={tone}>
          {tone} text
        </Text>
      ))}
      <Row>
        {(['xs', 'sm', 'md', 'lg'] as const).map((size) => (
          <Text key={size} size={size} inline>
            size {size}
          </Text>
        ))}
      </Row>
      <Text truncate weight="semibold">
        A very long line that does not fit in the column and is cut with an ellipsis at the end of the row.
      </Text>
      <Text>
        Inline <Code>pnpm test</Code> and a <Link href="https://example.com" onOpen={() => {}}>link</Link>.
      </Text>
      <Code block language="go">{'func main() {\n\tprintln("hi")\n}'}</Code>
    </Stack>
  ),
};

export const CollapsibleAndProgress: StoryObj = {
  render: () => (
    <Stack className="w-96 p-6">
      <Collapsible title="Closed by default">Hidden until opened.</Collapsible>
      <Collapsible title="Open card" variant="card" defaultOpen>
        <Text tone="muted">Details of the step.</Text>
      </Collapsible>
      <Progress value={30} />
      <Progress value={55} tone="success" />
      <Progress value={70} tone="warning" size="md" />
      <Progress value={90} tone="danger" size="md" />
    </Stack>
  ),
};
