<?php
// AMQP messages for check.sh: three published with one routing key, a fourth to the queue, fetched and acknowledged.
$connection = new AMQPConnection(['host' => (string) getenv('AMQP_HOST')]);
$connection->connect();
$channel = new AMQPChannel($connection);
$queue = new AMQPQueue($channel);
$queue->setName('orders');
$queue->setFlags(AMQP_DURABLE); // RabbitMQ 4 refuses transient queues
$queue->declareQueue();
$exchange = new AMQPExchange($channel); // the default exchange routes by queue name
for ($i = 1; $i <= 3; $i++) {
    $exchange->publish("order $i", 'order.created');
}
$exchange->publish('order 4', 'orders');
$message = $queue->get();
if ($message !== null) {
    $queue->ack($message->getDeliveryTag());
}
