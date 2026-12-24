// 命名句交給 aise 判斷與存名字(exit 2 = 是命名句)，然後攔下，不送給模型。
// 不寫進 omp 自己的名稱：omp 閒置時會把它當成目標送給模型
import { spawnSync } from "node:child_process";
import type { ExtensionAPI } from "@oh-my-pi/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	pi.on("input", (e, ctx) => {
		if (e.source === "extension" || !e.text.trimStart().startsWith("aise")) return;
		const session = ctx.sessionManager;
		const input = JSON.stringify({ session_id: session.getSessionId(), transcript_path: session.getSessionFile(), prompt: e.text });
		const r = spawnSync("aise", ["hook", "omp"], { input, encoding: "utf8", timeout: 5000 });
		if (r.status !== 2) return;
		ctx.ui.notify(r.stderr.trim());
		return { handled: true };
	});
}
