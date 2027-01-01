import { describe, expect, it } from 'vitest';
import { buildOtlpPayload, createTraceparent, startClientSpan } from './telemetry';

describe('telemetry', () => {
  it('traceparent は W3C Trace Context の形式(version 00、32 桁の traceId、16 桁の spanId、sampled)', () => {
    // Arrange
    const span = startClientSpan('HTTP GET', { 'http.request.method': 'GET' });

    // Act
    const value = createTraceparent(span.traceId, span.spanId);

    // Assert
    expect(value).toMatch(/^00-[0-9a-f]{32}-[0-9a-f]{16}-01$/);
    expect(span.traceparent).toBe(value);
  });

  it('OTLP の payload にスパンの ID・名前・属性・ステータスが入る', () => {
    // Arrange
    const span = startClientSpan('HTTP GET', { 'http.request.method': 'GET', 'url.path': '/api/orders' });

    // Act
    const payload = buildOtlpPayload(span, '2000000000', 'STATUS_CODE_UNSET', {
      'http.response.status_code': 200,
    }) as {
      resourceSpans: {
        scopeSpans: {
          spans: {
            traceId: string;
            spanId: string;
            name: string;
            kind: number;
            endTimeUnixNano: string;
            attributes: { key: string; value: Record<string, unknown> }[];
            status: { code: string };
          }[];
        }[];
      }[];
    };

    // Assert
    const s = payload.resourceSpans[0].scopeSpans[0].spans[0];
    expect(s.traceId).toBe(span.traceId);
    expect(s.spanId).toBe(span.spanId);
    expect(s.name).toBe('HTTP GET');
    expect(s.kind).toBe(3);
    expect(s.endTimeUnixNano).toBe('2000000000');
    expect(s.status.code).toBe('STATUS_CODE_UNSET');
    expect(s.attributes).toContainEqual({
      key: 'http.response.status_code',
      value: { intValue: '200' },
    });
  });
});
