// Executed as a one-shot Job inside the preview namespace with the working
// database role. Never print customer rows, response bodies or connection URLs.
import { isDeepStrictEqual } from 'node:util';
import { setTimeout as wait } from 'node:timers/promises';
import pg from 'pg';
import { createClient } from 'redis';
import amqp from 'amqplib';
import { required, QUEUE, log } from './env.js';

const mode = process.argv[2];
const db = new pg.Client({ connectionString: required('DATABASE_URL'), connectionTimeoutMillis: 8000 });
const cache = createClient({ url: required('REDIS_URL'), socket: { reconnectStrategy: false } });
cache.on('error', () => log('qa.cache.unavailable'));
let broker;
let checkpoint = 'connect';
function check(ok, name) {
  checkpoint = name;
  if (!ok) throw new Error('QA assertion failed');
}
async function api(path, options = {}) {
  return fetch(`http://api:8080${path}`, { ...options, signal: AbortSignal.timeout(8000) });
}
async function catalog() {
  const { rows } = await db.query('SELECT id, sku, name, price_cents FROM products ORDER BY id');
  return rows;
}
async function orders() {
  const { rows } = await db.query('SELECT count(*) AS total, count(notified_at) AS notified FROM orders');
  return rows[0];
}
async function baseline(channel) {
  // A fresh broker has no application queue. A passive check for a missing
  // queue closes that channel with NOT_FOUND. No other error proves absence.
  checkpoint = 'migrations';
  const { rows } = await db.query('SELECT version FROM schema_migrations ORDER BY version');
  check(isDeepStrictEqual(rows.map((row) => row.version), [1, 2, 3]), 'schema-version');
  await db.query('SELECT id, sku, price_cents FROM products LIMIT 0');
  // Both the default schema-only example and the reviewed product-only
  // acceptance fixture have no orders or prior delivery receipts.
  check((await orders()).total === '0', 'empty-orders');
  const deliveries = await db.query('SELECT 1 FROM notification_deliveries LIMIT 1');
  check(deliveries.rowCount === 0, 'empty-deliveries');
  check(await cache.dbSize() === 0, 'empty-cache');
  checkpoint = 'fresh-broker';
  let absent = false;
  try {
    await channel.checkQueue(QUEUE);
  } catch (err) {
    if (err.code !== 404) throw err;
    absent = true;
  }
  check(absent, 'fresh-broker');
}
async function verifyCatalog() {
  const expected = await catalog();
  const prepared = await cache.get('products');
  check(prepared !== null && isDeepStrictEqual(JSON.parse(prepared), expected), 'prepared-cache');
  const warm = await api('/api/products');
  check(warm.ok && isDeepStrictEqual(await warm.json(), expected), 'warm-catalog');
  await cache.del('products');
  const cold = await api('/api/products');
  check(cold.ok && isDeepStrictEqual(await cold.json(), expected), 'cold-catalog');
  const cached = await cache.get('products');
  check(cached !== null && isDeepStrictEqual(JSON.parse(cached), expected) && await cache.ttl('products') > 0, 'cache-refill');
}
async function waitForConsumer(channel) {
  checkpoint = 'worker-ready';
  // The worker may still be subscribing when its Deployment first turns Ready.
  const until = Date.now() + 30000;
  let queue;
  do {
    queue = await channel.checkQueue(QUEUE);
    if (queue.consumerCount > 0) break;
    await wait(250);
  } while (Date.now() < until);
  check(queue.consumerCount > 0 && queue.messageCount === 0, 'worker-ready');
}
async function verifyOrderValidation(channel) {
  await waitForConsumer(channel);
  const before = await orders();
  const invalid = await api('/api/orders', {
    method: 'POST', headers: { 'content-type': 'application/json' }, body: '{}',
  });
  check(invalid.status === 400, 'reject-empty-order');
  check(isDeepStrictEqual(await orders(), before), 'unchanged-orders');
  const queue = await channel.checkQueue(QUEUE);
  check(queue.consumerCount > 0 && queue.messageCount === 0, 'queue-idle');
}

// The seeded acceptance workflow must have an approved product. Do not
// invent one, skip the check, or make schema-only previews depend on it.
async function verifyNotification(channel) {
  await verifyCatalog();
  await waitForConsumer(channel);
  const [product] = await catalog();
  check(product !== undefined, 'approved-product');
  const response = await api('/api/orders', {
    method: 'POST', headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ sku: product.sku, quantity: 1, email: 'p5-preserved@example.invalid' }),
  });
  check(response.status === 201, 'order-created');
  const { id } = await response.json();
  check(Number.isInteger(id) && id > 0, 'order-id');
  const delivery = async (attempts) => {
    checkpoint = 'notification-' + attempts;
    const until = Date.now() + 20000;
    do {
      const { rows } = await db.query(
        `SELECT d.attempts, d.processed_at::text AS first, o.notified_at = d.processed_at AS matched
         FROM orders o JOIN notification_deliveries d ON d.order_id = o.id
         WHERE o.id = $1 AND o.product_id = $2 AND o.quantity = 1`, [id, product.id]);
      if (rows[0]?.attempts >= attempts) {
        check(rows[0].attempts === attempts && rows[0].matched, 'one-notification-effect');
        return rows[0].first;
      }
      await wait(200);
    } while (Date.now() < until);
    throw new Error('Worker exceeded the delivery deadline');
  };
  const first = await delivery(1);
  // Redeliver the actual order ID. A queue with no waiting messages alone
  // cannot prove the worker committed the result.
  const publisher = await broker.createConfirmChannel();
  try {
    publisher.sendToQueue(QUEUE, Buffer.from(JSON.stringify({ orderId: id })), { persistent: true });
    await publisher.waitForConfirms();
  } finally {
    await publisher.close();
  }
  check(await delivery(2) === first, 'stable-notification-time');
  check(isDeepStrictEqual(await orders(), { total: '1', notified: '1' }), 'one-order');
  const queue = await channel.checkQueue(QUEUE);
  check(queue.consumerCount > 0 && queue.messageCount === 0, 'queue-idle');
}
try {
  await db.connect();
  await cache.connect();
  broker = await amqp.connect(required('AMQP_URL'), { timeout: 8000 });
  broker.on('error', () => log('qa.broker.unavailable'));
  const channel = await broker.createChannel();
  channel.on('error', () => {}); // checkQueue reports the failure to its caller
  switch (mode) {
    case 'baseline': await baseline(channel); break;
    case 'warm':
      checkpoint = 'warm-cache';
      await cache.set('products', JSON.stringify(await catalog()), { EX: 900 });
      break;
    case 'catalog': await verifyCatalog(); break;
    case 'order-validation': await verifyOrderValidation(channel); break;
    case 'order-notification': await verifyNotification(channel); break;
    default: check(false, 'unknown-mode');
  }
  log('qa.passed', { mode });
} catch {
  log('qa.failed', { checkpoint });
  process.exitCode = 1;
} finally {
  await Promise.allSettled([db.end(), cache.isOpen && cache.quit(), broker?.close()]);
}
