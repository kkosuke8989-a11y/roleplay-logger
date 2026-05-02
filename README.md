# Roleplay Logger (Go版)

科学的根拠に基づく、社内ロープレ練習の記録Webアプリ。
Goの標準ライブラリのみで動作する、依存ゼロ・シングルバイナリのサーバーです。

## 採用フレームワークと出典

| 項目 | フレームワーク | 出典 |
|------|----------------|------|
| 練習設計 | Deliberate Practice | Ericsson, K. A. (1993) *Psychological Review* 100(3) |
| 目標設定 | SMART | Doran, G. T. (1981) *Management Review* 70(11) |
| 評価尺度 | BARS (行動基準評価尺度) | Smith & Kendall (1963) |
| フィードバック | SBI (Situation-Behavior-Impact) | Center for Creative Leadership |
| 振り返り | After Action Review | U.S. Army / Morrison & Meliza (1999) |
| 振り返り | KPT | (実務派生) |
| 動機づけ | 自己決定理論 (SDT) | Deci & Ryan (2000) |
| 研修評価 | Kirkpatrick 4 Levels | Kirkpatrick, D. L. (1959/1994) |
| フィードバック設計 | Feed-Up/Back/Forward | Hattie & Timperley (2007) |

## 起動

```bash
go run .
# → http://localhost:8080 をブラウザで開く

# ポート変更
PORT=3000 go run .
```

## エンドポイント

| メソッド | パス | 役割 |
|----------|------|------|
| GET  | `/`             | フォーム + 過去の記録一覧 |
| POST | `/records`      | フォーム送信 (HTMLフォーム) |
| GET  | `/records.csv`  | CSV ダウンロード |
| GET  | `/api/records`  | 全記録のJSON取得 |
| POST | `/api/records`  | JSON で1件作成 |
| GET  | `/healthz`      | ヘルスチェック |

## デプロイ (3パターン)

### A. Railway (推奨・最速)
1. https://railway.app/ にGitHubでログイン
2. New Project → Deploy from GitHub repo → このリポジトリを選択
3. 自動でビルド&公開、URL発行

### B. Fly.io
```bash
fly launch    # Dockerfileを自動検出
fly deploy
```

### C. ローカル / 社内サーバー
```bash
go build -o server .
./server
```

## データ

`data/records.jsonl` (JSON Lines形式・追記専用) に保存されます。
`.gitignore` 済みなのでコミットされません。
