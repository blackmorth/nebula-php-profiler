<?php
// Database calls for check.sh, each with its own column name to find its event: PDO and pgsql on PostgreSQL,
// mysqli on MariaDB.
$host = (string) getenv('POSTGRES_HOST');
$pdo = method_exists(PDO::class, 'connect') // PHP 8.4+: a Pdo\Pgsql, the driver's subclass
    ? PDO::connect("pgsql:host=$host;user=postgres;password=nebula")
    : new PDO("pgsql:host=$host;user=postgres;password=nebula");
$pdo->query('SELECT 1 AS pdo_query');
$pdo->prepare('SELECT $1 AS pdo_prepared')->execute([2]);

$pg = pg_connect("host=$host user=postgres password=nebula");
pg_query($pg, 'SELECT 1 AS pg_query');
pg_query_params($pg, 'SELECT $1 AS pg_query_params', [2]);

$mysqli = new mysqli((string) getenv('MARIADB_HOST'), 'root', 'nebula', 'nebula');
$mysqli->query('SELECT 1 AS mysqli_query');
mysqli_query($mysqli, 'SELECT 1 AS mysqli_procedural');
$statement = $mysqli->prepare('SELECT ? AS mysqli_prepared');
foreach ([1, 2, 3] as $id) {
    $statement->bind_param('i', $id);
    $statement->execute();
    $statement->get_result(); // read before the next command, or MySQL answers "out of sync"
}
$statement->close();
$procedural = mysqli_prepare($mysqli, 'SELECT ? AS mysqli_prepared_procedural');
mysqli_stmt_bind_param($procedural, 'i', $id);
mysqli_stmt_execute($procedural);
mysqli_stmt_get_result($procedural);
mysqli_stmt_close($procedural);
if (method_exists($mysqli, 'execute_query')) { // PHP 8.2+
    $mysqli->execute_query('SELECT ? AS mysqli_execute_query', [3]);
}
