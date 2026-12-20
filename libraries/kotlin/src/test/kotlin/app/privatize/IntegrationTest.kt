// Integration test against a running API (the local dev server by default). Uses the public demo key: 10 requests a
// minute, so this file makes 6 counted calls. Run: PRIVATIZE_INTEGRATION=1 gradle test --tests '*IntegrationTest*'
package app.privatize

import org.junit.jupiter.api.Assumptions.assumeTrue
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class IntegrationTest {
    private val baseUrl = System.getenv("PRIVATIZE_API_BASE")?.takeIf { it.isNotBlank() } ?: "http://localhost:8917"
    private val demoKey = "pvz_demo_pk_TryItFromTheDocsNoSignUpNeededdemo01"
    private val listedLink = "https://1-apple.com.tw/login" // on the scam feed in the local data

    private fun client() = Privatize(System.getenv("PRIVATIZE_API_KEY")?.takeIf { it.isNotBlank() } ?: demoKey, baseUrl)

    @BeforeTest
    fun onlyWhenAsked() = assumeTrue(System.getenv("PRIVATIZE_INTEGRATION") == "1", "set PRIVATIZE_INTEGRATION=1")

    @Test
    fun lookupDomainNamesMeta() {
        val d = client().lookupDomain("graph.facebook.com")
        assertEquals("Meta", d.company?.name)
        assertEquals("Social network", d.company?.roleLabel)
        assertTrue(d.listVersion.isNotEmpty() && d.updatedAt.isNotEmpty())
        assertTrue(d.response?.requestId?.startsWith("req_") == true)
        assertTrue(d.response?.rateLimit?.limit != null)
    }

    @Test
    fun getCompanyAndListCompanies() {
        val c = client()
        val meta = c.getCompany("meta")
        assertTrue("graph.facebook.com" in meta.domains)
        val page = c.listCompanies(limit = 2)
        assertEquals(2, page.data.size)
    }

    @Test
    fun checkLinkPrivatelyGivesTheSameAnswerAsCheckLink() {
        val c = client()
        val plain = c.checkLink(listedLink)
        val priv = c.checkLinkPrivately(listedLink)
        assertEquals("listed", plain.verdict)
        assertEquals(plain.host, priv.host)
        assertEquals(plain.verdict, priv.verdict)
        assertEquals(plain.match, priv.match)
        assertEquals(plain.listVersion, priv.listVersion)
    }

    @Test
    fun errorsComeBackAsPrivatizeExceptions() {
        val bad = Privatize("pvz_live_sk_not_a_real_key", baseUrl, maxRetries = 0)
        val e = kotlin.test.assertFailsWith<AuthenticationException> { bad.lookupDomain("example.org") }
        assertTrue(e.isInvalidKey)
        assertTrue(e.requestId?.startsWith("req_") == true)
        assertTrue(e.docUrl?.endsWith("errors#invalid_key") == true)
        try {
            client().lookupDomains(listOf("example.org"))
        } catch (denied: PermissionDeniedException) {
            assertEquals("demo_key_not_allowed", denied.code) // the demo key can't batch
        }
    }
}
