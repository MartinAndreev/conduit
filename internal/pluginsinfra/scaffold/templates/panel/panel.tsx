import { Button, Card, EmptyState, Input, Row, Stack, Text, definePanel, host, useEffect, useState } from "@conduit/plugin";

function Panel() {
  const [items, setItems] = useState<string[]>([]);
  const [draft, setDraft] = useState("");

  useEffect(() => {
    host.storage.get("items").then((saved) => Array.isArray(saved) && setItems(saved));
  }, []);

  function save(next: string[]) {
    setItems(next);
    host.storage.set("items", next);
  }

  function add() {
    if (!draft.trim()) return;
    save([...items, draft.trim()]);
    setDraft("");
  }

  return (
    <Stack gap="md">
      <Row gap="sm">
        <Input value={draft} onChange={setDraft} onSubmit={add} placeholder="New item" />
        <Button tone="primary" onClick={add} disabled={!draft.trim()}>
          Add
        </Button>
      </Row>
      {items.length === 0 && <EmptyState icon="list" title="Nothing here yet" description="Add the first item above." />}
      {items.map((item, index) => (
        <Card key={index}>
          <Row justify="between" align="center">
            <Text>{item}</Text>
            <Button tone="ghost" size="sm" onClick={() => save(items.filter((_, other) => other !== index))}>
              Remove
            </Button>
          </Row>
        </Card>
      ))}
    </Stack>
  );
}

export default definePanel(Panel);
