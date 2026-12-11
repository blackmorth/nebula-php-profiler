<?php
// A deliberately slow shop: each page hides classic problems for Nebula to reveal.
//   /products  the same query for each product (N+1), a warning and a deprecation per row, exceptions caught in a loop
//   /checkout  an HTTP call per cart item to the stock service, itself profiled as a called service
//   /report    CPU-bound work that keeps every row it builds in memory
//   /api/stock the stock service: slow on purpose

namespace App;

use JsonException;
use PDO;

// No strict_types on purpose: in coercive mode, null given to a string parameter is a deprecation that PHP lets
// through (and Nebula reports), as in much code still running; strict mode would make it a TypeError.

final class Database
{
    private const FILE = '/tmp/nebula-demo-shop.sqlite';

    public static function connect(): PDO
    {
        if (!is_file(self::FILE)) {
            self::create();
        }
        return new PDO('sqlite:' . self::FILE, options: [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
    }

    // Built in a temporary file and renamed, so that concurrent first requests never see half a database.
    private static function create(): void
    {
        $temporary = self::FILE . '.' . getmypid();
        $db = new PDO('sqlite:' . $temporary, options: [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
        $db->exec('CREATE TABLE brand (id INTEGER PRIMARY KEY, name TEXT)');
        $db->exec('CREATE TABLE product (id INTEGER PRIMARY KEY, name TEXT, price REAL, brand_id INTEGER, note TEXT, attributes TEXT)');
        $db->exec('CREATE TABLE stock (product_id INTEGER PRIMARY KEY, quantity INTEGER)');
        for ($b = 1; $b <= 8; $b++) {
            $db->exec("INSERT INTO brand VALUES ($b, 'Brand $b')");
        }
        $insert = $db->prepare('INSERT INTO product VALUES (?, ?, ?, ?, ?, ?)');
        for ($p = 1; $p <= 60; $p++) {
            $attributes = $p % 4 === 0 ? '{broken' : json_encode(['color' => 'blue', 'size' => $p % 5]);
            $insert->execute([$p, "Product $p", $p * 3 % 97 + 0.99, $p % 8 + 1, $p % 3 === 0 ? null : 'In stock soon', $attributes]);
            $db->exec("INSERT INTO stock VALUES ($p, " . ($p * 7 % 23) . ')');
        }
        rename($temporary, self::FILE);
    }
}

final class ProductRepository
{
    public function __construct(private readonly PDO $db)
    {
    }

    /** @return list<array<string, mixed>> */
    public function all(): array
    {
        return $this->db->query('SELECT * FROM product ORDER BY id')->fetchAll(PDO::FETCH_ASSOC);
    }

    /** One query per call: called for each product, it is the N+1 problem. A JOIN would do. */
    public function brand(int $id): string
    {
        $query = $this->db->prepare('SELECT name FROM brand WHERE id = ?');
        $query->execute([$id]);
        return (string) $query->fetchColumn();
    }
}

final class Slugger
{
    // Builds its transliteration table on every call instead of once: CPU time hidden in a small helper.
    public function slug(string $text): string
    {
        $table = [];
        foreach (mb_str_split('àáâäãåçèéêëìíîïñòóôöõùúûüýÿ') as $i => $accented) {
            $table[$accented] = 'aaaaaaceeeeiiiinooooouuuuyy'[$i];
        }
        for ($round = 0; $round < 40; $round++) {
            $text = strtr(mb_strtolower($text), $table);
        }
        return trim((string) preg_replace('/[^a-z0-9]+/', '-', $text), '-');
    }
}

function renderProducts(): string
{
    $repository = new ProductRepository(Database::connect());
    $slugger = new Slugger();
    $html = '';
    foreach ($repository->all() as $product) {
        try {
            $attributes = json_decode($product['attributes'], true, flags: JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            $attributes = [];
        }
        $html .= sprintf(
            "<li><a href=\"/p/%s\">%s</a> by %s: %s € %s %s</li>\n",
            $slugger->slug($product['name'] . ' ' . str_repeat('Édition spéciale ', 20)),
            htmlspecialchars($product['name']),
            htmlspecialchars($repository->brand((int) $product['brand_id'])),
            number_format((float) $product['price'] * (1 - ($product['discount'] ?? 0) / 100), 2, ',', ' '),
            htmlspecialchars($product['note']), // null for some products: a deprecation
            $attributes['colour'], // the key is "color": a warning
        );
    }
    return "<ul>\n$html</ul>";
}

function checkout(): string
{
    $html = '';
    foreach ([3, 17, 42, 8, 25, 51] as $id) {
        // One call per item though the service could take a list. The headers make it profile its part too.
        $curl = curl_init("http://web/api/stock?id=$id");
        curl_setopt_array($curl, [CURLOPT_RETURNTRANSFER => true, CURLOPT_HTTPHEADER => propagationHeaders()]);
        $stock = json_decode((string) curl_exec($curl), true);
        $html .= sprintf("<li>Product %d: %d left</li>\n", $id, $stock['quantity'] ?? 0);
    }
    return "<ul>\n$html</ul>" . renderProducts();
}

/** @return list<string> */
function propagationHeaders(): array
{
    if (!function_exists('nebula_propagation_headers')) {
        return [];
    }
    $headers = [];
    foreach (nebula_propagation_headers() as $name => $value) {
        $headers[] = "$name: $value";
    }
    return $headers;
}

function stock(): string
{
    usleep(25_000); // a slow service
    $query = Database::connect()->prepare('SELECT quantity FROM stock WHERE product_id = ?');
    $query->execute([(int) ($_GET['id'] ?? 0)]);
    header('Content-Type: application/json');
    return json_encode(['quantity' => (int) $query->fetchColumn()]);
}

function report(): string
{
    $rows = [];
    $total = 0.0;
    for ($i = 1; $i < 250_000; $i++) {
        $total += sqrt($i) / $i;
        $rows[] = ['line' => $i, 'label' => "Line $i", 'value' => $total]; // all kept until the end
    }
    return sprintf('<p>%d lines, total %.4f</p>', count($rows), $total);
}

$path = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH);
if ($path === '/api/stock') {
    echo stock();
    return;
}
$body = match ($path) {
    '/products' => renderProducts(),
    '/checkout' => checkout(),
    '/report' => report(),
    default => '<p>Try /products, /checkout or /report with the X-Nebula-Profile: 1 header.</p>',
};
echo "<!doctype html><title>Nebula demo shop</title>\n$body\n";
