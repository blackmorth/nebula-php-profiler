package profile

import (
	"strings"
	"testing"
)

func TestGroupLibraries(t *testing.T) {
	app := map[string]bool{"App": true}
	frames := []string{
		"{main}",
		"Symfony\\Component\\HttpKernel\\Kernel::handle",
		"Symfony\\Component\\HttpKernel\\HttpKernel::handle",
		"Symfony\\Component\\HttpKernel\\HttpKernel::handleRaw",
		"App\\Controller\\Shop::list",
		"App\\Repository\\Products::all",
		"App\\Repository\\Products::query",
		"Doctrine\\ORM\\EntityRepository::findBy",
		"Doctrine\\DBAL\\Connection::executeQuery",
		"PDOStatement::execute",
	}
	// A Twig component: Symfony UX and Twig alternate between two templates.
	component := []string{
		"home.html.twig::block_body",
		"Symfony\\UX\\TwigComponent\\ComponentRuntime::render",
		"Symfony\\UX\\TwigComponent\\ComponentRenderer::render",
		"Twig\\Template::render",
		"Twig\\Template::display",
		"components/Hero.html.twig::doDisplay",
	}
	if got, want := strings.Join(groupLibraries(component, app), " > "),
		"home.html.twig::block_body > Symfony\\UX\\TwigComponent\\ComponentRuntime::render > Symfony › Twig … > Twig\\Template::display > components/Hero.html.twig::doDisplay"; got != want {
		t.Errorf("groupLibraries across libraries:\n got %s\nwant %s", got, want)
	}
	got := strings.Join(groupLibraries(frames, app), " > ")
	want := "{main} > Symfony\\Component\\HttpKernel\\Kernel::handle > Symfony … > Symfony\\Component\\HttpKernel\\HttpKernel::handleRaw" +
		" > App\\Controller\\Shop::list > App\\Repository\\Products::all > App\\Repository\\Products::query" +
		" > Doctrine\\ORM\\EntityRepository::findBy > Doctrine\\DBAL\\Connection::executeQuery > PDOStatement::execute"
	if got != want {
		t.Errorf("groupLibraries:\n got %s\nwant %s", got, want)
	}
	if lib := libraryOf("{closure:App\\X::y():3}"); lib != "" {
		t.Errorf("a closure belongs to no library, got %q", lib)
	}
}
