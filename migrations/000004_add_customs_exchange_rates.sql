-- Created at: 2026-12-09T08:44:35Z
-- Need Postgres- or SQLite-only SQL? Nest -- @postgres / -- @sqlite blocks
-- inside @UP or @DOWN: see
-- https://github.com/OpenNSW/tools/tree/main/migrator#driver-specific-sql

-- @UP
-- The exchange rates Customs publishes each week (https://www.customs.gov.lk/exchange-rates/),
-- one row per currency: rate is the LKR value of one unit of it. An admin replaces every row
-- at once each week, through the exchange rates admin API. Only SLTB fills this table, to
-- convert a CusDec's invoice amounts to LKR for its statistical value; in every other
-- database it stays empty. LKR itself is never stored: its rate is always 1.
CREATE TABLE customs_exchange_rates (
	currency_code char(3) NOT NULL PRIMARY KEY
		CONSTRAINT chk_customs_exchange_rates_currency_code CHECK (currency_code ~ '^[A-Z]{3}$' AND currency_code <> 'LKR'),
	rate numeric(18, 6) NOT NULL
		CONSTRAINT chk_customs_exchange_rates_rate CHECK (rate > 0),
	effective_from date NOT NULL,
	effective_to date NOT NULL,
	source_url text NOT NULL,
	updated_at timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT chk_customs_exchange_rates_effective_dates CHECK (effective_from <= effective_to)
);

-- @DOWN
DROP TABLE IF EXISTS customs_exchange_rates;
