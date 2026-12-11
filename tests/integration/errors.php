<?php
// Errors for features-check.sh: a framework-like handler that swallows them all, a deprecation raised in a loop,
// a warning, and exceptions caught in a loop.
set_error_handler(fn () => true);

class Cart {}

function fill(Cart $cart): void
{
    for ($i = 0; $i < 300; $i++) {
        $cart->{"p$i"} = $i;
    }
}

function quantity(array $line): int
{
    return (int) $line['qty'];
}

function stock(int $sku): int
{
    if ($sku % 2) {
        throw new DomainException("out of stock: $sku");
    }
    return 1;
}

fill(new Cart());
quantity([]);
for ($sku = 0; $sku < 12; $sku++) {
    try {
        stock($sku);
    } catch (DomainException) {
    }
}
