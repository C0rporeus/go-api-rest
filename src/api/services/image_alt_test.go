package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	models "backend-yonathan/src/models"
	"backend-yonathan/src/repository/memory"

	"github.com/gofiber/fiber/v3"
)

func TestGalleryAltFollowsValidatedURL(t *testing.T) {
	t.Setenv("GCS_BUCKET_NAME", "bucket")
	p := experiencePayload{
		ImageURLs: []string{"bad", "https://storage.googleapis.com/bucket/a.png?X-Goog-Signature=123", "https://cdn/b.png"},
		ImageAlts: []string{"bad", "  <b>CI</b> & CD ", strings.Repeat("á", 502)},
	}
	sanitizePayload(&p)
	if len(p.ImageURLs) != 2 || p.ImageURLs[0] != "https://storage.googleapis.com/bucket/a.png" || len(p.ImageAlts) != 2 || p.ImageAlts[0] != "CI & CD" || len([]rune(p.ImageAlts[1])) != 500 {
		t.Fatalf("invalid gallery: %+v", p)
	}
	old := models.Experience{ImageURLs: p.ImageURLs, ImageAlts: p.ImageAlts}
	legacy := experiencePayload{ImageURLs: []string{p.ImageURLs[1], p.ImageURLs[0]}}
	if got := updatedImageAlts(old, legacy); got[1] != "CI & CD" {
		t.Fatalf("lost caption %v", got)
	}
}

func TestInlineAltSurvivesSanitizationCardsAndStaticHTML(t *testing.T) {
	p := experiencePayload{Body: `<img alt="GitOps: CI &amp; CD &#34;prod&#34;" src="https://cdn/a.png?a=1&amp;b=2" onerror="x()"><img src="https://cdn/flujo_de-c%C3%B3digo.png?token=secret"><img src="https://cdn/icon.png" alt="">`}
	sanitizePayload(&p)
	item := models.Experience{Title: "Título", Body: p.Body, ID: "post", Visibility: "public", Tags: []string{"blog"}}
	card := toCardView(item)
	if len(card.ImageAlts) != 1 || card.ImageAlts[0] != `GitOps: CI & CD "prod"` || card.ImageURLs[0] != "https://cdn/a.png?a=1&b=2" {
		t.Fatalf("card %+v, body %s", card, p.Body)
	}
	stubBlogShell(t, func(context.Context, string) (string, error) { return testBlogShell, nil })
	_, page := getBlogPage(t, newBlogTestApp(t, item), "/blog/post/")
	for _, want := range []string{`og:image:alt" content="GitOps: CI &amp; CD &#34;prod&#34;"`, `twitter:image:alt" content="GitOps: CI &amp; CD &#34;prod&#34;"`, `alt="GitOps: CI &amp; CD &#34;prod&#34;"`, `alt="flujo de código"`, `alt=""`} {
		if !strings.Contains(page, want) {
			t.Errorf("missing %s in %s", want, page)
		}
	}
	if strings.Contains(page, "onerror") || strings.Count(page, "<img ") != 3 {
		t.Errorf("unexpected images %s", page)
	}
}

func TestStaticCoverAndLegacyImageFallback(t *testing.T) {
	item := models.Experience{Title: "GitOps", ImageURLs: []string{"https://cdn/cover.png"}, ImageAlts: []string{`Mi "portada"`}, Body: `<img src="https://cdn/55ba8524-46fb-4076-8559-16766d9b149d.jpg?sig=secret">`}
	page := blogStaticArticle(item)
	if !strings.Contains(page, `alt="Mi &#34;portada&#34;"`) || !strings.Contains(page, `alt="GitOps"`) || strings.Count(page, "<img ") != 2 {
		t.Fatal(page)
	}
}

func TestLegacyAltUsesMostRecentSection(t *testing.T) {
	item := models.Experience{Title: "GitOps", Body: `<h2><strong>CI &amp; CD</strong></h2><img src="https://cdn/55ba8524-46fb-4076-8559-16766d9b149d.jpg"><h3>Despliegue</h3><img src="https://cdn/IMG_1234.jpg">`}
	got, first := bodyImages(item.Body, item.Title, true)
	if first.alt != "CI & CD" || contentCover(item) != first || !strings.Contains(got, `alt="Despliegue"`) {
		t.Fatalf("%+v %s", first, got)
	}
	if again, _ := bodyImages(got, item.Title, true); again != got {
		t.Error("rendering twice changed HTML")
	}
}

func TestImageAltsRoundTrip(t *testing.T) {
	for _, resource := range []string{"experiences", "skills"} {
		t.Run(resource, func(t *testing.T) {
			repo := memory.NewExperienceRepository()
			app := fiber.New()
			path := "/api/private/" + resource
			if resource == "experiences" {
				svc := NewExperienceService(repo)
				app.Post(path, svc.CreateExperience)
				app.Put(path+"/:id", svc.UpdateExperience)
			} else {
				svc := NewSkillService(repo)
				app.Post(path, svc.CreateSkill)
				app.Put(path+"/:id", svc.UpdateSkill)
			}
			save := func(method, endpoint, alt string) string {
				body := `{"title":"GitOps","imageUrls":["https://cdn.test/a.png"],"imageAlts":["` + alt + `"]}`
				req := httptest.NewRequest(method, endpoint, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				res, err := app.Test(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = res.Body.Close() }()
				var result models.Experience
				if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
					t.Fatal(err)
				}
				stored, err := repo.GetByID(t.Context(), result.ID)
				if err != nil || len(stored.ImageAlts) != 1 || stored.ImageAlts[0] != alt {
					t.Fatalf("%s: stored alts %v, error %v", method, stored.ImageAlts, err)
				}
				return result.ID
			}
			id := save(http.MethodPost, path, "flujo gitops")
			save(http.MethodPut, path+"/"+id, "Flujo de entrega con Argo CD")
		})
	}
}
