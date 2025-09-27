// ESM（モジュール）として評価されます。std/os/console なし。
// print が無い環境でもエラーにならないようにフォールバック
const out = typeof print === "function" ? print : () => {};

out("Hello from ESM!");
out("2 + 3 = " + (2 + 3));
out("Date.now() = " + Date.now());
