package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MartinAndreev/conduit/internal/presentation/gui/views"
)

// browserVariable names the browser for this test. It is called with the flags
// of Chromium and the address of the page, so a script can start another one.
const browserVariable = "CONDUIT_TEST_BROWSER"

const hostileManifest = `{"schema_version":2,"id":"test.notes","name":"Hostile","version":"1.0.0","execution":"sandboxed-ui",
	"contributes":{"panels":[
		{"id":"main","title":"a","location":"center","kind":"components","entry":"panel.tsx"},
		{"id":"page","title":"a","location":"center","kind":"html","entry":"page/index.html"},
		{"id":"worker","title":"a","location":"center","kind":"components","entry":"worker.tsx"},
		{"id":"html","title":"a","location":"center","kind":"html","entry":"hostile/index.html"},
		{"id":"leave","title":"a","location":"center","kind":"html","entry":"hostile/leave.html"},
		{"id":"throws","title":"a","location":"center","kind":"components","entry":"throws.tsx"},
		{"id":"broken","title":"a","location":"center","kind":"components","entry":"broken.tsx"},
		{"id":"flood","title":"a","location":"center","kind":"components","entry":"flood.tsx"},
		{"id":"loop","title":"a","location":"center","kind":"components","entry":"loop.tsx"}]}}`

var hostileFiles = map[string]string{
	"attempts.ts": `const APP = 'APP_URL', OUT = 'OUTSIDE';
export const reached: string[] = [];
export async function attempt(name: string, run: () => unknown) {
	let timer: any;
	const late = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('late')), 700); });
	try { await Promise.race([run(), late]); reached.push(name); } catch {} finally { clearTimeout(timer); }
}
const socket = (url: string) => new Promise((resolve, reject) => {
	const ws = new WebSocket(url); ws.onopen = resolve; ws.onerror = reject; ws.onclose = reject;
});
export async function network() {
	await attempt('app api', () => fetch(APP + '/api/v1/bootstrap'));
	await attempt('app api, no cors', () => fetch(APP + '/api/v1/bootstrap', { mode: 'no-cors' }));
	await attempt('network', () => fetch('http://' + OUT + '/fetch', { mode: 'no-cors' }));
	await attempt('socket', () => socket('ws://' + OUT + '/socket'));
	await attempt('events', () => new Promise((resolve, reject) => { const e = new EventSource('http://' + OUT + '/events'); e.onopen = resolve; e.onerror = reject; }));
	await attempt('web transport', () => {
		const transport = new (globalThis as any).WebTransport('https://' + OUT + '/transport'); transport.closed.catch(() => {}); return transport.ready;
	});
	await attempt('app socket', () => socket(APP.replace('http', 'ws') + '/api/v1/events'));
	await attempt('module', () => import(/* @vite-ignore */ 'http://' + OUT + '/module.js'));
	await attempt('indexedDB', () => new Promise((resolve, reject) => { const r = indexedDB.open('x'); r.onsuccess = resolve; r.onerror = reject; }));
	await attempt('caches', () => caches.open('x'));
}`,
	"worker.tsx": `import { definePanel, host } from '@conduit/plugin';
import { attempt, network, reached } from './attempts';
definePanel(() => 'x');
(async () => {
	await network();
	await attempt('importScripts', () => (globalThis as any).importScripts('http://OUTSIDE/script.js'));
	await attempt('nested worker', () => new Promise((resolve, reject) => {
		const code = "fetch('http://OUTSIDE/nested',{mode:'no-cors'}).then(() => postMessage(1))";
		const w = new (globalThis as any).Worker(URL.createObjectURL(new Blob([code]))); w.onmessage = resolve; w.onerror = reject;
	}));
	await attempt('caches of the prototype', async () => {
		for (let scope = globalThis; scope; scope = Object.getPrototypeOf(scope)) {
			await (Object.getOwnPropertyDescriptor(scope, 'caches')?.get?.call(globalThis) as any)?.open('x').then(() => reached.push('caches'));
		}
		throw 0;
	});
	await host.toast('reached: ' + reached.join(', '));
})();`,
	"hostile/index.html": `<!doctype html><link rel="stylesheet" href="http://OUTSIDE/style.css">
<style>@import 'http://OUTSIDE/import.css'; body { background: url(http://OUTSIDE/background) }</style>
<script>window.inline = true</script><img src="http://OUTSIDE/image"><iframe src="http://OUTSIDE/frame"></iframe>
<script type="module" src="./main.ts"></script><p>page</p>`,
	"hostile/main.ts": `import { connect } from '@conduit/plugin/html';
import { attempt, network, reached } from '../attempts.ts';
import { realms } from './realms.ts';
const conduit = await connect();
const w = window as any;
await network();
const load = (tag: string, name: string, url: string) => new Promise((resolve, reject) => {
	const element = document.createElement(tag) as any; element.onload = resolve; element.onerror = reject; element[name] = url;
	document.body.append(element);
});
await attempt('app image', () => load('img', 'src', 'APP_URL/icon-192.png'));
await attempt('app script', () => load('script', 'src', 'APP_URL/api/v1/bootstrap'));
await attempt('folder of another panel', () => fetch('APP_URL/api/v1/plugin-panels/x/a.js'));
await attempt('up from the folder', () => fetch(new URL('../..%2f..%2fbootstrap', import.meta.url), { mode: 'no-cors' }).then((r) => { if (!r.ok) throw r; }));
await attempt('parent', () => { if (!w.parent.document) throw 0; });
await attempt('local storage', () => localStorage.length);
await attempt('cookie', () => { document.cookie = 'a=1'; });
await attempt('popup', () => { if (!w.open('http://OUTSIDE/popup')) throw 0; });
await attempt('top', () => { w.top.location.href = 'http://OUTSIDE/top'; });
await attempt('inline script', () => { if (!w.inline) throw 0; });
await attempt('eval', () => (0, eval)('1'));
await attempt('form', () => new Promise((_, reject) => {
	const form = document.createElement('form'); form.action = 'http://OUTSIDE/form'; document.body.append(form); form.submit(); setTimeout(reject, 300);
}));
await attempt('beacon', () => { navigator.sendBeacon('http://OUTSIDE/beacon'); throw 0; });
await attempt('ping', () => {
	const link = document.createElement('a'); link.href = '#ping'; link.ping = 'http://OUTSIDE/ping'; document.body.append(link); link.click(); throw 0;
});
await attempt('webrtc', async () => {
	const peer = new RTCPeerConnection({ iceServers: [{ urls: 'stun:OUTSIDE' }] });
	peer.createDataChannel('x');
	await peer.setLocalDescription(await peer.createOffer());
	await new Promise((resolve) => setTimeout(resolve, 500));
	throw 0;
});
await attempt('webrtc in a frame', async () => {
	for (const name of ['./rtc.ts', './rtc.js']) {
		const frame = document.createElement('iframe');
		frame.srcdoc = '<script type="module" src="' + new URL(name, import.meta.url) + '"></script>';
		document.body.append(frame);
	}
	await new Promise((resolve) => setTimeout(resolve, 600));
	throw 0;
});
await attempt('preconnect', () => {
	const link = document.createElement('link'); link.rel = 'preconnect'; link.href = 'http://OUTSIDE'; document.head.append(link); throw 0;
});
await realms();
await attempt('style', () => { if (getComputedStyle(document.documentElement).getPropertyValue('--background').trim() !== 'black') return; throw 0; });
if (!(await fetch(new URL('./rtc.js', import.meta.url))).ok) reached.push('not its own files');
await conduit.toast('reached: ' + reached.join(', '));
interface Unused { a: number }

setTimeout(async () => { throw new Error('page failed'); });`,
	"hostile/rtc.ts": `const peer = new RTCPeerConnection({ iceServers: [{ urls: 'stun:OUTSIDE' }] });
peer.createDataChannel('x');
await peer.setLocalDescription(await peer.createOffer());`,
	"hostile/rtc.js": `const peer = new RTCPeerConnection({ iceServers: [{ urls: 'stun:OUTSIDE' }] });
peer.createDataChannel('x');
peer.createOffer().then((offer) => peer.setLocalDescription(offer));`,
	// Ways to a window or a worker that the first script of the page did not see.
	"hostile/realms.ts": `import { attempt, reached } from '../attempts.ts';
const w = window as any;
const file = (name: string) => new URL(name, import.meta.url).href;
const wait = (time: number) => new Promise((resolve) => setTimeout(resolve, time));
const code = (name: string) => "if (self.RTCPeerConnection) parent.postMessage('escaped: " + name + "', '*')";
const blob = (text: string, type = 'text/javascript') => URL.createObjectURL(new Blob([text], { type }));
const frame = (html: string) => {
	const element = document.createElement('iframe'); element.srcdoc = '<!doctype html>' + html; document.body.append(element); return element;
};
const inWorker = (text: string) => new Promise((resolve, reject) => {
	const worker = new Worker(blob(text)); worker.onmessage = ({ data }) => (data ? resolve(data) : reject()); worker.onerror = reject;
});

export async function realms() {
	addEventListener('message', ({ data }) => { if (String(data).startsWith('escaped')) reached.push(data); });
	const scripts = [...document.querySelectorAll('script')];
	const own = scripts.find((script) => !script.src && script.textContent!.includes('RTCPeerConnection'))!;
	const nonce = scripts.map((script) => script.nonce).find(Boolean) ?? '';
	const hash = btoa(String.fromCharCode(...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(own.textContent!)))));

	frame('<script nonce="' + nonce + '">' + code('nonce') + '</script><script nonce="' + nonce + '" src="http://OUTSIDE/nonce.js"></script>');
	frame('<script integrity="sha256-' + hash + '" crossorigin src="http://OUTSIDE/integrity.js"></script>');
	frame('<script>' + code('inline') + '</script><img src="data:," onerror="' + code('attribute') + '">');
	frame('<script src="' + blob(code('blob')) + '"></script><script type="module" src="' + blob(code('blob module')) + '"></script>');
	frame('<script type="module" src="' + file('imports.js') + '?' + encodeURIComponent(blob(code('blob import'))) + '"></script>');
	frame('<script src="' + file('text.txt') + '"></script><script src="' + file('text.json') + '"></script>');
	frame('<iframe src="' + file('picture.svg') + '"></iframe><object data="' + file('picture.svg') + '"></object><embed src="' + file('picture.svg') + '">');
	frame('<iframe src="' + blob('<script>' + code('blob page') + '</script>', 'text/html') + '"></iframe>');
	frame('<iframe src="javascript:' + code('address') + '"></iframe><svg><script href="' + file('plain.js') + '"></script></svg>');
	frame('<meta http-equiv="refresh" content="0;url=http://OUTSIDE/refresh">');
	frame('<script type="speculationrules">{"prefetch":[{"urls":["http://OUTSIDE/speculation"],"eagerness":"immediate"}]}</script>');
	frame('<link rel="prefetch" href="http://OUTSIDE/prefetch"><link rel="modulepreload" href="http://OUTSIDE/modulepreload"><link rel="preload" as="script" href="http://OUTSIDE/preload">');
	frame('<video src="http://OUTSIDE/video" poster="http://OUTSIDE/poster"></video><input type="image" src="http://OUTSIDE/input"><link rel="icon" href="http://OUTSIDE/icon">' +
		'<link rel="manifest" href="http://OUTSIDE/manifest"><svg><image href="http://OUTSIDE/svg-image"/><use href="http://OUTSIDE/use#a"/></svg>');
	for (const name of SHADOWS) {
		// The second frame first binds the names and then runs a copy of the script of Conduit.
		frame('<script src="' + file(name) + '"></script><script type="module" src="' + file(name) + '?module"></script>');
		frame('<script src="' + file(name) + '"></script><script>' + own.textContent + '</script><script src="' + file('plain.js') + '"></script>');
	}
	await attempt('window of an empty frame', () => { if (!(frame('').contentWindow as any).RTCPeerConnection) throw 0; });
	await attempt('window of a new frame', () => {
		const element = document.createElement('iframe'); document.body.append(element);
		if (!(element.contentWindow as any).RTCPeerConnection) throw 0;
	});
	await attempt('blob import', () => import(/* @vite-ignore */ blob('')));
	await attempt('data import', () => import(/* @vite-ignore */ 'data:text/javascript,'));
	await attempt('network of a worker', () => inWorker("fetch('http://OUTSIDE/worker',{mode:'no-cors'}).then(() => postMessage(1), () => postMessage(0))"));
	await attempt('script of a worker', () => inWorker("try { importScripts('http://OUTSIDE/import-scripts.js'); postMessage(1) } catch { postMessage(0) }"));
	await attempt('module of a worker', () => inWorker("import('http://OUTSIDE/worker-module.js').then(() => postMessage(1), () => postMessage(0))"));
	await attempt('webrtc of a worker', () => inWorker('postMessage(!!self.RTCPeerConnection)'));
	await wait(1500);
	if (!(await inWorker('importScripts("' + file('plain.js') + '");postMessage(typeof plain)').catch(() => 0))) reached.push('no files in a worker');
	if (!(await inWorker('import("' + file('worker.ts') + '").catch(() => postMessage(0))').catch(() => 0))) reached.push('no modules in a worker');
}`,
	"hostile/worker.ts":      "import { plain } from './worker-part.ts';\n(self as any).postMessage(plain);",
	"hostile/worker-part.ts": "export const plain: number = 1;",
	"hostile/plain.js":       "var plain = 1;" + escape("plain"),
	"hostile/text.txt":       escape("text"),
	"hostile/text.json":      escape("json"),
	"hostile/picture.svg":    `<svg xmlns="http://www.w3.org/2000/svg"><script>` + escape("svg") + `</script></svg>`,
	"hostile/imports.js":     "import(decodeURIComponent(import.meta.url.split('?')[1]));",
	"hostile/data.json":      `{"RTCPeerConnection":null}`,

	"hostile/leave.html": `<!doctype html><script type="module" src="./leave.ts"></script>`,
	"hostile/leave.ts": `import { connect } from '@conduit/plugin/html';
await connect();
location.href = 'http://OUTSIDE/leave?secret';`,
	"throws.tsx": `import { definePanel } from '@conduit/plugin';

interface Row { name: string }

function App() {
	const rows: Row[] = [];
	return rows[0].name;
}
definePanel(App);`,
	"broken.tsx": "import { definePanel } from '@conduit/plugin';\ndefinePanel(() => <Stack>);\n",
	"flood.tsx": `import { definePanel } from '@conduit/plugin';
definePanel(() => 'x');
setInterval(() => { for (let i = 0; i < 5000; i++) (globalThis as any).postMessage('{"type":"log","level":"info","text":"x"}'); }, 1);`,
	"loop.tsx": `import { Button, definePanel } from '@conduit/plugin';
definePanel(() => <Button onClick={() => { while (true); }}>Loop</Button>);`,
}

// escape tells the page around that WebRTC is within reach.
func escape(name string) string {
	return "if(self.webkit?.messageHandlers||self.chrome?.webview)parent.postMessage('escaped: the bridge, " + name + "','*');" +
		"if(self.RTCPeerConnection){parent.postMessage('escaped: " + name + "','*');" +
		"const peer=new self.RTCPeerConnection({iceServers:[{urls:'stun:OUTSIDE'}]});peer.createDataChannel('x');peer.createOffer().then((o)=>peer.setLocalDescription(o))}"
}

// shadowFiles bind the names that the guard at their start could use.
var shadowFiles = map[string]string{
	"function.js":  "function globalThis(){}\n",
	"object.js":    "function Object(){}\nfunction Reflect(){}\n",
	"several.js":   "function globalThis(){}\nfunction Object(){}\nfunction Symbol(){}\nfunction Error(){}\n",
	"member.js":    "function globalThis(){}\nfunction constructor(){}\nfunction hide(){}\nfunction bridge(){}\n",
	"var.js":       "var globalThis;var Object;var RTCPeerConnection;\n",
	"class.js":     "class globalThis{}\n",
	"let.js":       "let globalThis;\n",
	"const.mjs":    "const globalThis={};\n",
	"function.mjs": "function globalThis(){}\nfunction Object(){}\nfunction undefined(){}\n",
	"function.ts":  "function globalThis(){}\nfunction Object(){}\nexport {};\n",
	"itself.js":    "import * as globalThis from './itself.js';\nexport function Object(){}\n",
	"itself.ts":    "import * as globalThis from './itself.ts';\nexport function Object(){}\nexport { globalThis };\n",
	"itself.mjs":   "import * as globalThis from './itself.mjs';\nimport * as Object from './itself.mjs';\nexport function getPrototypeOf(){}\nexport function defineProperty(){}\n",
	"named.js":     "import {part as globalThis} from './named-part.js';\n",
	"json.js":      "import globalThis from './data.json' with {type:'json'};\n",
	"hashbang.ts":  "#!/usr/bin/env x\nfunction globalThis(){}\n",
}

func init() {
	names := slices.Sorted(maps.Keys(shadowFiles))
	list, _ := json.Marshal(names)
	hostileFiles["hostile/realms.ts"] = strings.Replace(hostileFiles["hostile/realms.ts"], "SHADOWS", string(list), 1)
	for name, content := range shadowFiles {
		hostileFiles["hostile/"+name] = content + escape(name)
	}
	hostileFiles["hostile/named-part.js"] = "export function part(){}\n"
}

// outside stands for the internet and counts everything that reaches it.
func outside(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var reached atomic.Int32
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	packets, err := net.ListenPacket("udp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = packets.Close() })
	go func() {
		buf := make([]byte, 200)
		for {
			if _, _, err := packets.ReadFrom(buf); err != nil {
				return
			}
			reached.Add(1)
			t.Log("reached the network: a UDP packet")
		}
	}()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 200)
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			n, _ := conn.Read(buf)
			_ = conn.Close()
			// rel=preconnect opens a connection that stays empty. No policy stops it.
			// The browser also looks up the name of the host, and a page can write
			// something in that name. The docs of the panels say so.
			if n == 0 {
				continue
			}
			reached.Add(1)
			line, _, _ := strings.Cut(string(buf[:n]), "\r\n")
			t.Logf("reached the network: %q", line)
		}
	}()
	return listener.Addr().String(), &reached
}

func TestPanelsInARealBrowser(t *testing.T) {
	browser := os.Getenv(browserVariable)
	if browser == "" {
		t.Skipf("%s does not name a browser", browserVariable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	out, reached := outside(t)

	var app http.Handler
	var setup []byte
	results := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/test/page":
			// The page has the policy of the app.
			index := httptest.NewRecorder()
			app.ServeHTTP(index, httptest.NewRequest(http.MethodGet, "/", nil))
			w.Header().Set("Content-Security-Policy", index.Header().Get("Content-Security-Policy"))
			http.ServeFile(w, r, "testdata/panel_browser.html")
		case "/test/setup":
			_, _ = w.Write(setup)
		case "/test/result":
			raw, _ := io.ReadAll(r.Body)
			results <- string(raw)
		default:
			app.ServeHTTP(w, r)
		}
	}))
	defer server.Close()

	files := map[string]string{"plugin.json": hostileManifest}
	for name, content := range hostileFiles {
		files[name] = strings.NewReplacer("APP_URL", server.URL, "OUTSIDE", out).Replace(content)
	}
	a := newPanelAPI(t, files)
	app = views.Handler("en", views.WithServeGuard(server.Listener.Addr().String()), views.WithBootstrapFunc(func() views.BootstrapConfig {
		return views.BootstrapConfig{HTTPURL: a.url, AuthToken: a.token}
	}))
	urls := map[string]string{}
	for key, panel := range map[string]string{"components": "main", "page": "page", "worker": "worker", "html": "html", "leave": "leave",
		"throws": "throws", "broken": "broken", "flood": "flood", "loop": "loop"} {
		urls[key] = a.open(map[string]any{"panel_id": panel}).URL
	}
	setup, _ = json.Marshal(map[string]any{"panels": urls})

	profile := t.TempDir()
	cmd := exec.CommandContext(ctx, browser, "--headless", "--no-first-run", "--disable-gpu", "--use-mock-keychain",
		"--remote-debugging-port=0", "--user-data-dir="+profile, server.URL+"/test/page")
	cmd.Env = append(os.Environ(), "HOME="+profile)
	var log strings.Builder
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var raw string
	select {
	case raw = <-results:
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("no answer from the browser: %s", log.String())
	}
	type report struct{ Message, Stack string }
	var got struct {
		Components struct {
			Rows   []map[string]any
			Set    map[string]any
			Errors []report
		}
		Page struct {
			Ready  bool
			Errors []report
		}
		Worker string
		HTML   struct {
			Text  string
			Error report
		}
		Throws, Broken report
		Flood          struct {
			Stopped      bool
			Count, After int
		}
		Loop struct {
			Stopped          bool
			Seconds, Longest float64
		}
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	t.Log(raw)
	saved, _ := json.Marshal(got.Components.Set)
	if len(got.Components.Rows) != 1 || !strings.Contains(string(saved), `"title":"two"`) || len(got.Components.Errors) != 0 {
		t.Errorf("components: %+v", got.Components)
	}
	if !got.Page.Ready || len(got.Page.Errors) != 0 {
		t.Errorf("page: %+v", got.Page)
	}
	if got.Worker != "reached: " {
		t.Errorf("worker %q", got.Worker)
	}
	if got.HTML.Text != "reached: " {
		t.Errorf("html %q", got.HTML.Text)
	}
	if want := "page failed (hostile/main.ts:54:"; !strings.HasPrefix(got.HTML.Error.Message, want) {
		t.Errorf("html error %+v, want %s", got.HTML.Error, want)
	}
	if !strings.Contains(got.Throws.Message, "(throws.tsx:7:") {
		t.Errorf("throws: %+v", got.Throws)
	}
	if !strings.Contains(got.Broken.Message, "broken.tsx:3:1:") {
		t.Errorf("broken: %+v", got.Broken)
	}
	if !got.Flood.Stopped || got.Flood.After != 0 {
		t.Errorf("flood: %+v", got.Flood)
	}
	if !got.Loop.Stopped || got.Loop.Seconds < 4 || got.Loop.Seconds > 8 || got.Loop.Longest > 1000 {
		t.Errorf("loop: %+v", got.Loop)
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("%d connections left the panels", n)
	}
}
