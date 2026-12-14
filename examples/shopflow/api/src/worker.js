// Notifications worker: consumes order events and marks orders as notified.
// (A real worker would send an email; previews must never send real ones.)
import pg from 'pg';
import amqp from 'amqplib';
import { required, QUEUE, log } from './env.js';

const db = new pg.Pool({ connectionString: required('DATABASE_URL'), max: 2 });
const broker = await amqp.connect(required('AMQP_URL'));
const channel = await broker.createChannel();
await channel.assertQueue(QUEUE, { durable: true });
await channel.prefetch(10);

await channel.consume(QUEUE, async (msg) => {
  if (msg === null) return;
  try {
    const { orderId } = JSON.parse(msg.content.toString());
    // An AMQP acknowledgement can be lost after a successful DB write.
    // Count each delivery, but record the business result only once, in
    // the same statement. This demo never contacts an email service.
    const result = await db.query(
      `WITH delivery AS (
         INSERT INTO notification_deliveries (order_id)
         SELECT id FROM orders WHERE id = $1
         ON CONFLICT (order_id) DO UPDATE SET attempts = notification_deliveries.attempts + 1
         RETURNING order_id, processed_at
       )
       UPDATE orders o SET notified_at = d.processed_at
       FROM delivery d WHERE o.id = d.order_id AND o.notified_at IS NULL`, [orderId]);
    log(result.rowCount === 1 ? 'notification.sent' : 'notification.skipped', { orderId });
    channel.ack(msg);
  } catch (err) {
    log('notification.failed', { message: err.message });
    channel.nack(msg, false, false);
  }
});
log('worker.ready', { queue: QUEUE });

for (const signal of ['SIGTERM', 'SIGINT']) {
  process.on(signal, async () => {
    log('worker.stopping', { signal });
    await Promise.allSettled([channel.close(), broker.close(), db.end()]);
    process.exit(0);
  });
}
