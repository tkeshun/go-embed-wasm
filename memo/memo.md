./wasm-embed-sample 2025/09/27 17:51:32 call: module closed with exit_code(0)

原因
インスタンス化時に_start(wasiのエントリーポイント)が実行されたあと、proc_exit(0)でモジュールが終了してしまう
そのあとaddを読んでもmodule closed with exit_code(0)となる

InstantiateModule の第3引数に WithStartFunctions() を指定して、開始関数の自動実行を無効化すると止められる


