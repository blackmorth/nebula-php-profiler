<?php
// A deliberately slow shop: each page hides a classic performance problem for the profiler to reveal.

declare(strict_types=1);

final class ProductRepository
{
    /** One "query" per call: called in a loop, it is the N+1 problem. */
    public function find(int $id): array
    {
        usleep(400); // network round trip to the database
        return ['id' => $id, 'name' => "Product $id", 'price' => $id * 3 % 97 + 0.99];
    }

    /** @return list<int> */
    public function ids(): array
    {
        usleep(2_000);
        return range(1, 120);
    }
}

final class PriceFormatter
{
    public function format(float $price): string
    {
        // Rebuilt for every price instead of once: CPU time hidden in a helper.
        $locale = str_repeat('fr_BE', 200);
        return number_format($price, 2, ',', ' ') . ' €' . substr($locale, 0, 0);
    }
}

function renderProducts(): string
{
    $repository = new ProductRepository();
    $formatter = new PriceFormatter();
    $html = '';
    foreach ($repository->ids() as $id) {
        $product = $repository->find($id);
        $html .= sprintf("<li>%s: %s</li>\n", htmlspecialchars($product['name']), $formatter->format($product['price']));
    }
    return "<ul>\n$html</ul>";
}

function slowReport(): string
{
    $total = 0.0;
    for ($i = 1; $i < 3_000_000; $i++) {
        $total += sqrt($i) / $i;
    }
    return sprintf('<p>Report total: %.4f</p>', $total);
}

function callExternalApi(): string
{
    usleep(150_000); // a remote HTTP call
    return '<p>Shipping rates loaded.</p>';
}

$path = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
$body = match ($path) {
    '/products' => renderProducts(),
    '/report' => slowReport(),
    '/checkout' => callExternalApi() . renderProducts(),
    default => '<p>Try /products, /report or /checkout with the X-Nebula-Profile: 1 header.</p>',
};
echo "<!doctype html><title>Nebula demo shop</title>\n$body\n";
