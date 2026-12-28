import { connect } from "@conduit/plugin/html";

const conduit = await connect();

function useTheme(theme) {
  document.documentElement.style.colorScheme = theme.colorScheme;
  for (const [name, value] of Object.entries(theme.vars)) {
    document.documentElement.style.setProperty(name, value);
  }
  draw();
}

function draw() {
  const canvas = document.getElementById("drawing");
  const context = canvas.getContext("2d");
  context.clearRect(0, 0, canvas.width, canvas.height);
  context.strokeStyle = getComputedStyle(document.body).color;
  context.beginPath();
  for (let x = 0; x <= canvas.width; x += 2) {
    context.lineTo(x, canvas.height / 2 + Math.sin(x / 20) * 60);
  }
  context.stroke();
}

useTheme(conduit.theme);
conduit.onTheme(useTheme);
document.getElementById("hello").addEventListener("click", () => {
  conduit.host.toast({ tone: "success", text: "Hello from __PLUGIN_NAME__" });
});
