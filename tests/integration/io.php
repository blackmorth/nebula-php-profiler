<?php
// Database queries, HTTP calls and file reads, for io-check.sh: an N+1 loop, a failing query, curl alone and
// curl_multi (the way Guzzle calls), a URL read with file_get_contents. The HTTP server is php -S on port 8099.
namespace App;

final class PostController
{
    public function list(\PDO $db): void
    {
        $posts = $db->query('SELECT id, author_id FROM post')->fetchAll();
        $author = $db->prepare('SELECT name FROM author WHERE id = ?');
        foreach ($posts as $post) {
            $author->execute([$post['author_id']]);
            $author->fetchAll();
        }
        try {
            $db->query('SELECT * FROM missing_table');
        } catch (\PDOException) {
        }
        file_get_contents(__FILE__);
        file_get_contents('http://127.0.0.1:8099/photo-1.jpg');

        $single = curl_init('http://127.0.0.1:8099/missing');
        curl_setopt($single, CURLOPT_RETURNTRANSFER, true);
        curl_exec($single);

        $multi = curl_multi_init();
        $handles = [];
        foreach ([1, 2, 3] as $i) {
            $handle = curl_init("http://127.0.0.1:8099/photo-$i.jpg");
            curl_setopt($handle, CURLOPT_RETURNTRANSFER, true);
            curl_multi_add_handle($multi, $handle);
            $handles[] = $handle;
        }
        do {
            curl_multi_exec($multi, $running);
            curl_multi_select($multi, 0.1);
        } while ($running);
        foreach ($handles as $handle) {
            curl_multi_remove_handle($multi, $handle);
        }
    }
}

$db = new \PDO('sqlite::memory:', null, null, [\PDO::ATTR_ERRMODE => \PDO::ERRMODE_EXCEPTION]);
$db->exec('CREATE TABLE author (id INTEGER, name TEXT)');
$db->exec('CREATE TABLE post (id INTEGER, author_id INTEGER)');
for ($i = 1; $i <= 8; $i++) {
    $db->exec("INSERT INTO author VALUES ($i, 'author $i'); INSERT INTO post VALUES ($i, $i)");
}
(new PostController())->list($db);

// PHP 8.4+: PDO::connect() returns a driver subclass, whose inherited methods are copies of PDO's.
if (class_exists(\Pdo\Sqlite::class)) {
    \PDO::connect('sqlite::memory:')->query('SELECT 1 AS from_driver_subclass');
} else {
    $db->query('SELECT 1 AS from_driver_subclass');
}
