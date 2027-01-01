// ブラウザ側の計装(トレース)。
// API 呼び出しごとに W3C Trace Context の traceparent ヘッダーを作り、API のトレースの続きにする。
// スパンは Web タスクの ADOT Collector(OTLP HTTP、/otlp/v1/traces)へ送り、X-Ray で API のスパンと並べる。
// 依存を増やさないため、OTLP/HTTP の JSON はここで組み立てる。

// 16 進文字列(桁数を固定する)。
function randomHex(bytes: number): string {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return Array.from(buf, (b) => b.toString(16).padStart(2, '0')).join('');
}

export interface ClientSpan {
  traceId: string;
  spanId: string;
  traceparent: string;
  name: string;
  startTimeUnixNano: string;
  attributes: Record<string, string | number | boolean>;
}

// W3C Trace Context の traceparent ヘッダーの値(version 00、sampled フラグ 01)。
export function createTraceparent(traceId: string, spanId: string): string {
  return `00-${traceId}-${spanId}-01`;
}

// クライアントスパンを開始する。traceId は 32 桁、spanId は 16 桁の 16 進。
export function startClientSpan(
  name: string,
  attributes: Record<string, string | number | boolean> = {},
): ClientSpan {
  const traceId = randomHex(16);
  const spanId = randomHex(8);
  return {
    traceId,
    spanId,
    traceparent: createTraceparent(traceId, spanId),
    name,
    startTimeUnixNano: nowUnixNano(),
    attributes: { ...attributes },
  };
}

// 現在時刻をナノ秒の文字列で返す(OTLP JSON は int64 を文字列で表す)。
export function nowUnixNano(): string {
  return (BigInt(Date.now()) * 1_000_000n).toString();
}

// OTLP/HTTP の JSON に、1 つのスパンを入れた payload を組み立てる。
export function buildOtlpPayload(
  span: ClientSpan,
  endTimeUnixNano: string,
  statusCode: 'STATUS_CODE_UNSET' | 'STATUS_CODE_ERROR',
  extraAttributes: Record<string, string | number | boolean> = {},
): object {
  const attributes = { ...span.attributes, ...extraAttributes };
  return {
    resourceSpans: [
      {
        resource: {
          attributes: [
            { key: 'service.name', value: { stringValue: 'orders-web' } },
          ],
        },
        scopeSpans: [
          {
            scope: { name: 'orders-web' },
            spans: [
              {
                traceId: span.traceId,
                spanId: span.spanId,
                name: span.name,
                kind: 3, // SPAN_KIND_CLIENT
                startTimeUnixNano: span.startTimeUnixNano,
                endTimeUnixNano,
                attributes: Object.entries(attributes).map(([key, value]) => ({
                  key,
                  value:
                    typeof value === 'number'
                      ? { intValue: String(Math.trunc(value)) }
                      : typeof value === 'boolean'
                        ? { boolValue: value }
                        : { stringValue: value },
                })),
                status: { code: statusCode },
              },
            ],
          },
        ],
      },
    ],
  };
}

// スパンを OTLP/HTTP(JSON)で Collector に送る。失敗してもアプリの動作には影響させない。
// テストでは送らない(collector が居ない環境で未処理のリクエストにしない)。
export function exportSpan(
  span: ClientSpan,
  statusCode: 'STATUS_CODE_UNSET' | 'STATUS_CODE_ERROR',
  extraAttributes: Record<string, string | number | boolean> = {},
): void {
  if (import.meta.env.MODE === 'test') {
    return;
  }
  const payload = buildOtlpPayload(span, nowUnixNano(), statusCode, extraAttributes);
  void fetch('/otlp/v1/traces', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
    keepalive: true,
  }).catch(() => {
    // テレメトリの送信失敗で画面の操作を止めない。
  });
}
