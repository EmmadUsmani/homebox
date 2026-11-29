import RFB from "./novnc.js";

const message = document.getElementById("message");
const reconnect = document.getElementById("reconnect");
const screen = document.getElementById("screen");

function disconnected(text) {
    message.textContent = text;
    reconnect.hidden = false;
}

async function connect() {
    reconnect.hidden = true;
    message.textContent = "Connecting to Windows…";
    try {
        const response = await fetch("credentials");
        if (!response.ok) throw new Error();
        const credentials = await response.json();
        const endpoint = new URL("websockify", location.href);
        endpoint.protocol = "ws:";
        const rfb = new RFB(screen, endpoint.href, { credentials });
        rfb.scaleViewport = true;
        let rejected = false;
        rfb.addEventListener("connect", () => {
            message.textContent = "Connected";
            rfb.focus();
        });
        rfb.addEventListener("securityfailure", () => { rejected = true; });
        rfb.addEventListener("disconnect", () => {
            disconnected(rejected ? "Windows desktop authentication failed." : "Disconnected.");
        });
    } catch {
        disconnected("Windows desktop is unavailable.");
    }
}

reconnect.addEventListener("click", connect);
void connect();
