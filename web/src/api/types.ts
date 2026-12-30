export type AlertStatus = 'open' | 'reviewed' | 'dismissed' | 'escalated';
export type DecisionAction = 'review' | 'dismiss' | 'escalate';

export interface AlertSummary {
  id: number;
  day: string;               // "2022-09-11"
  source_sha256: string;
  row: number;               // zero-based row in the original source file
  rank: number;              // 1..100 within its day
  status: AlertStatus;
  score: number;             // 0..1, prioritization signal, NOT a probability
  model_version: string;     // "flow-v1"
  timestamp: string;         // "2022-09-11 08:54:00", no timezone. Display as-is.
  amount_millionths: number; // integer; 14790140000 = 14,790.14
  currency: string;          // "US Dollar"
  format: string;            // "ACH", "Wire", ...
}

export interface AlertPage { items: AlertSummary[]; total: number; }

export interface EarlierSameDay {
  sender_sent: number; sender_received: number;
  recipient_received: number; recipient_sent: number;
  sender_recipients: number; recipient_senders: number;
  prior_pair_count: number;
}

export interface Driver { feature: string; value: number; log_odds_effect: number; }

export interface Decision {
  action: DecisionAction;
  note: string;
  actor: string;             // "local-demo"
  timestamp: string;         // RFC 3339 UTC, e.g. "2026-12-28T18:04:11.123Z"
}

export interface AlertDetail extends AlertSummary {
  sender: string;            // "1:8001B9F20" = bank 1, account 8001B9F20
  recipient: string;
  received_millionths: number;
  receiving_currency: string;
  earlier_same_day: EarlierSameDay | null;   // may be null; handle it
  sender_sent_last_hour: number;
  sender_received_last_hour: number;
  drivers: Driver[] | null;                  // may be null; handle it
  history: Decision[];                       // oldest first
}

export interface DecisionResult { status: AlertStatus; decision: Decision; }

export type DayStatus = 'ready' | 'scoring' | 'completed' | 'failed';

export interface ReplayDay {
  dataset: string;
  day: string;               // "2022-09-10"
  source_sha256: string;
  rows: number;              // payments in the day
  status: DayStatus;
  alerts: number;            // 0 unless completed
  error: string;             // "" unless failed
}
