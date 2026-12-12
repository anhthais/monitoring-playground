-- Demo merchants. Keys are local-only test values.
INSERT INTO paylens_payment.apps (app_id, name, key1, key2) VALUES
  ('1001', 'Bean & Brew Coffee', 'k1-1001-bean-brew', 'k2-1001-bean-brew'),
  ('1002', 'QuickMart',          'k1-1002-quickmart', 'k2-1002-quickmart'),
  ('1003', 'BookNook',           'k1-1003-booknook',  'k2-1003-booknook');

-- bank_clearing mirrors money outside the wallet; it goes negative on topups
-- so that the sum of all balances stays exactly 0.
INSERT INTO paylens_wallet.accounts (owner_type, owner_id) VALUES
  ('SYSTEM',   'bank_clearing'),
  ('MERCHANT', '1001'),
  ('MERCHANT', '1002'),
  ('MERCHANT', '1003');
