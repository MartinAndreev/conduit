import { Button, Callout, KeyValue, Spinner, Stack, definePanel, host, useEffect, useState } from "@conduit/plugin";

interface Info {
  host: string;
  system: string;
  uptime: number;
}

function Panel() {
  const [info, setInfo] = useState<Info | null>(null);
  const [error, setError] = useState("");

  async function load() {
    setError("");
    try {
      setInfo((await host.backend.call("system.info", {})) as Info);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    }
  }

  useEffect(() => {
    load();
  }, []);

  return (
    <Stack gap="md">
      {error && (
        <Callout tone="danger" title="The process did not answer">
          {error}
        </Callout>
      )}
      {!info && !error && <Spinner label="Loading" />}
      {info && (
        <KeyValue
          items={[
            { label: "Computer", value: info.host },
            { label: "System", value: info.system },
            { label: "Running for", value: `${info.uptime} s` },
          ]}
        />
      )}
      <Button onClick={load}>Refresh</Button>
    </Stack>
  );
}

export default definePanel(Panel);
