import { connect } from "@conduit/plugin/html";

// Conduit also sets the colors of its theme on the page, as CSS variables.
const conduit = await connect();
const canvas = document.querySelector("canvas")!;
const context = canvas.getContext("2d")!;

function draw() {
  context.clearRect(0, 0, canvas.width, canvas.height);
  context.strokeStyle = getComputedStyle(document.body).color;
  context.beginPath();
  for (let x = 0; x <= canvas.width; x += 2) {
    context.lineTo(x, canvas.height / 2 + Math.sin(x / 20) * 60);
  }
  context.stroke();
}

draw();
conduit.onTheme(draw);
document.getElementById("hello")!.addEventListener("click", () => {
  conduit.toast({ tone: "success", text: "Hello from __PLUGIN_NAME__" });
});
