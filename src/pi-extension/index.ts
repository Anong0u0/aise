// 命名句交給 aise 判斷與存名字(exit 2 = 是命名句)，然後攔下，不送給模型
import { spawnSync } from "node:child_process";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	pi.on("input", (e, ctx) => {
		if (e.source === "extension" || !e.text.trimStart().startsWith("aise")) return;
		const session = ctx.sessionManager;
		const input = JSON.stringify({
			session_id: session.getSessionId(),
			session_name: session.getSessionName(),
			transcript_path: session.getSessionFile(),
			prompt: e.text,
		});
		const r = spawnSync("aise", ["hook", "pi"], { input, encoding: "utf8", timeout: 5000 });
		if (r.status !== 2) return;
		if (r.stdout) pi.setSessionName(r.stdout); // 存好的名字，pi 自己的 /resume 也看得到
		ctx.ui.notify(r.stderr.trim());
		return { action: "handled" };
	});
}
