// 命名句交給 aise 判斷與存名字(exit 2 = 是命名句)，然後丟掉：不送給模型，也不留在輸入框。
// 不能跑 mod 的 Claude Code 會改用 hooks.json 裡的 UserPromptSubmit。
export const register = (on) => {
  let dropped
  on('prompt.submit', async ($, e, next) => {
    if (e.command || e.isMeta || !e.text.trimStart().startsWith('aise')) return next(e)
    const { transcriptPath } = await $.session.info()
    const stdin = JSON.stringify({ session_id: await $.session.id(), transcript_path: transcriptPath, prompt: e.text })
    const r = await $.process.run(['aise', 'hook', 'claude'], { stdin })
    if (r.exitCode !== 2) return next(e)
    dropped = e.text
    return { drop: r.stderr.trim().replaceAll('\n', '  ') } // 換行會顯示成亂碼
  })
  // Claude Code 會把丟掉的句子放回輸入框，看到就清掉
  on('prompt.change', async ($, e, next) => {
    const result = await next(e)
    if (dropped !== undefined && e.text === dropped) {
      dropped = undefined
      void $.prompt.fill({ text: '' })
    }
    return result
  })
}
