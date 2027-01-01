import { execFileSync } from 'node:child_process'
import { defineConfig } from 'vitepress'
import { fileURLToPath } from 'url'
import path from 'path'
import { relativeLinksPlugin } from './relative-links.js'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const websiteNodeModules = path.resolve(__dirname, '../node_modules')

// Rewrite paths to map source directories to desired URL structure
// Paths are relative to srcDir (parent directory)
// IMPORTANT: Specific rewrites must come BEFORE wildcards
//
// Hoisted so relative-links.js can apply the same table to relative
// markdown links (see the `markdown` option below).
const rewrites = {
  // Website homepage
  'website/index.md': 'index.md',
  'website/convert.md': 'convert.md',

  // Docs section - specific files first
  'docs/quickstart.md': 'quickstart.md',
  'docs/examples/README.md': 'examples/index.md',

  // Root-level docs to development section
  'CONTRIBUTING.md': 'development/contributing.md',
  'CODE_OF_CONDUCT.md': 'development/code-of-conduct.md',
  'SECURITY-POSTURE.md': 'development/security-posture.md',

  // GLX CLI documentation — per-command pages auto-generated under docs/cli/
  // by `make docs-cli`. The CLI README (overview + install) is the /cli landing
  // page; the hand-written command index lives at /cli/commands; the wildcard
  // handles per-command pages at /cli/glx_init etc.
  'glx/README.md': 'cli.md',
  'docs/cli/index.md': 'cli/commands.md',
  'docs/cli/:page*': 'cli/:page*',

  'docs/examples/basic-family/README.md': 'examples/basic-family/index.md',
  'docs/examples/complete-family/README.md': 'examples/complete-family/index.md',
  'docs/examples/minimal/README.md': 'examples/minimal/index.md',
  'docs/examples/single-file/README.md': 'examples/single-file/index.md',
  'docs/examples/temporal-properties/README.md': 'examples/temporal-properties/index.md',
  'docs/examples/participant-assertions/README.md': 'examples/participant-assertions/index.md',
  'docs/examples/assertion-workflow/README.md': 'examples/assertion-workflow/index.md',
  'docs/examples/westeros/README.md': 'examples/westeros/index.md',
  'docs/guides/:page*': 'guides/:page*',
  'docs/examples/:page*': 'examples/:page*',
  'docs/decisions/README.md': 'decisions/index.md',
  'docs/decisions/:page*': 'decisions/:page*',

  // Specification section - specific files first, then wildcards
  'specification/README.md': 'specification/index.md',
  'specification/schema/README.md': 'specification/schema/index.md',
  'specification/4-entity-types/README.md': 'specification/4-entity-types/index.md',
  'specification/5-standard-vocabularies/README.md':
    'specification/5-standard-vocabularies/index.md',
  'specification/:page*': 'specification/:page*'
}


const config = {
  title: 'GENEALOGIX',
  description: 'A modern, evidence-first, Git-native genealogy data standard',

  // Set the base URL for Cloudflare Pages deployment
  base: '/',

  // Set source directory to parent (repository root)
  // This allows VitePress to access all markdown files in the repo
  srcDir: '..',

  // Exclude vendored markdown so the build (and sitemap) only indexes our own
  // pages. Specifically:
  // - node_modules: vendored deps.
  // - AGENTS.md and CLAUDE.md files anywhere: internal agent instruction files
  //   (each CLAUDE.md is a one-line import stub of the AGENTS.md beside it); the
  //   `feedback_no_claude_artifacts` rule keeps these out of public output.
  // - docs/superpowers/**: internal planning and implementation specs that
  //   should not be served from the public site.
  // - docs/gedcom-spec/**: bundled GEDCOM specification PDFs and per-version
  //   README files that reference those PDFs via local relative paths. The
  //   PDFs are large binaries we don't publish to the website (they live in
  //   git for local reference); excluding the READMEs avoids 80+ dead
  //   `<version>/part_NN_pages_X-Y.pdf` links in the rendered site.
  // - glx/testdata/**: internal test-fixture READMEs documenting the
  //   GEDCOM corpora used by `make test`; not user-facing content.
  // - glx/defaults/README.md: developer note for the embedded vocab defaults.
  // - tools/**: developer docs for build/CI tooling (e.g. tools/driftcheck);
  //   its README links to .claude/ files that VitePress doesn't build.
  // - .changes/**: changie changelog fragments and per-version files (#858).
  //   The assembled CHANGELOG.md is the published page; the fragment sources,
  //   the header template, and the per-version build inputs are not.
  srcExclude: [
    '**/node_modules/**',
    '**/AGENTS.md',
    '**/CLAUDE.md',
    'docs/superpowers/**',
    'docs/gedcom-spec/**',
    'glx/testdata/**',
    'glx/defaults/**',
    'glx/publish/**',
    'tools/**',
    'scripts/**',
    '.changes/**',
  ],

  head: [['link', { rel: 'icon', href: '/logo.svg', type: 'image/svg+xml' }]],
  // The converter gets its own document without the site's analytics script.
  transformHead({ pageData }) {
    if (pageData.relativePath === 'convert.md') return
    return [
      ['script', { async: '', src: 'https://www.googletagmanager.com/gtag/js?id=G-N2YJJJFE6K' }],
      ['script', {}, 'window.dataLayer = window.dataLayer || [];\nfunction gtag(){dataLayer.push(arguments);}\ngtag(\'js\', new Date());\ngtag(\'config\', \'G-N2YJJJFE6K\');']
    ]
  },

  // Sitemap generation
  sitemap: {
    hostname: 'https://genealogix.io'
  },

  // Vite configuration for file watching in Docker/WSL
  vite: {
    server: {
      watch: {
        usePolling: true,
        interval: 100
      }
    },
    resolve: {
      alias: {
        'vue/server-renderer': path.resolve(websiteNodeModules, 'vue/server-renderer'),
        'vue': path.resolve(websiteNodeModules, 'vue')
      }
    }
  },

  rewrites,

  // Make relative markdown links (the form GitHub needs) resolve on the
  // website too, by mapping them through `rewrites` before VitePress
  // normalises and dead-link-checks them. See relative-links.js. (#1196)
  markdown: {
    config(md) {
      md.use(relativeLinksPlugin, { srcDir: path.resolve(__dirname, '../..'), rewrites })
    }
  },

  themeConfig: {
    // Site logo and branding
    logo: '/logo.svg',
    siteTitle: 'GENEALOGIX',

    // Navigation bar
    nav: [
      { text: 'Home', link: '/' },
      { text: 'Quickstart', link: '/quickstart' },
      {
        text: 'Tools',
        items: [
          { text: 'GEDCOM ↔ GLX Converter', link: '/convert' }
        ]
      },
      { text: 'CLI', link: '/cli' },
      {
        text: 'Specification',
        items: [
          { text: 'Overview', link: '/specification/' },
          { text: 'Introduction', link: '/specification/1-introduction' },
          { text: 'Core Concepts', link: '/specification/2-core-concepts' },
          { text: 'Entity Types', link: '/specification/4-entity-types/' },
          { text: 'Standard Vocabularies', link: '/specification/5-standard-vocabularies/' },
          { text: 'Glossary', link: '/specification/6-glossary' },
          { text: 'JSON Schemas', link: '/specification/schema/' }
        ]
      },
      {
        text: 'Guides',
        items: [
          { text: 'Hands-On CLI Guide', link: '/guides/hands-on-cli-guide' },
          { text: 'CLI Plugins', link: '/guides/cli-plugins' },
          { text: 'Best Practices', link: '/guides/best-practices' },
          { text: 'Git Workflow', link: '/guides/git-workflow' },
          { text: 'Migration from GEDCOM', link: '/guides/migration-from-gedcom' }
        ]
      },
      { text: 'Examples', link: '/examples/' },
      {
        text: 'Development',
        items: [
          { text: 'Contributing Guide', link: '/development/contributing' },
          { text: 'Code of Conduct', link: '/development/code-of-conduct' },
          { text: 'Architecture Decisions', link: '/decisions/' }
        ]
      },
      {
        text: 'Links',
        items: [
          { text: 'GitHub', link: 'https://github.com/genealogix/glx' },
          { text: 'Discord', link: 'https://genealogix.io/discord' },
          { text: 'Discussions', link: 'https://github.com/genealogix/glx/discussions' },
          { text: 'Issues', link: 'https://github.com/genealogix/glx/issues' }
        ]
      }
    ],

    // Sidebar configuration
    sidebar: {
      '/specification/': [
        {
          text: 'Specification',
          items: [
            { text: 'Overview', link: '/specification/' },
            { text: 'Introduction', link: '/specification/1-introduction' },
            { text: 'Archive Organization', link: '/specification/3-archive-organization' }
          ]
        },
        {
          text: 'Core Concepts',
          items: [
            { text: 'Overview', link: '/specification/2-core-concepts' },
            {
              text: 'Archive-Owned Vocabularies',
              link: '/specification/2-core-concepts#archive-owned-vocabularies'
            },
            {
              text: 'Entity Relationships',
              link: '/specification/2-core-concepts#entity-relationships'
            },
            { text: 'Data Types', link: '/specification/2-core-concepts#data-types' },
            {
              text: 'Properties',
              link: '/specification/2-core-concepts#properties-recording-conclusions'
            },
            {
              text: 'Assertions',
              link: '/specification/2-core-concepts#assertion-aware-data-model'
            },
            { text: 'Evidence Chain', link: '/specification/2-core-concepts#evidence-chain' },
            { text: 'Collaboration', link: '/specification/2-core-concepts#collaboration' }
          ]
        },
        {
          text: 'Entity Types',
          items: [
            { text: 'Overview', link: '/specification/4-entity-types/' },
            { text: 'Vocabularies', link: '/specification/4-entity-types/vocabularies' },
            { text: 'Person', link: '/specification/4-entity-types/person' },
            { text: 'Relationship', link: '/specification/4-entity-types/relationship' },
            { text: 'Event', link: '/specification/4-entity-types/event' },
            { text: 'Place', link: '/specification/4-entity-types/place' },
            { text: 'Source', link: '/specification/4-entity-types/source' },
            { text: 'Citation', link: '/specification/4-entity-types/citation' },
            { text: 'Assertion', link: '/specification/4-entity-types/assertion' },
            { text: 'Repository', link: '/specification/4-entity-types/repository' },
            { text: 'Media', link: '/specification/4-entity-types/media' },
            { text: 'Research Log', link: '/specification/4-entity-types/research-log' }
          ]
        },
        {
          text: 'Standard Vocabularies',
          link: '/specification/5-standard-vocabularies/'
        },
        {
          text: 'Glossary',
          link: '/specification/6-glossary'
        },
        {
          text: 'Schemas',
          items: [{ text: 'JSON Schemas', link: '/specification/schema/' }]
        }
      ],
      '/specification/5-standard-vocabularies/': [
        {
          text: 'Specification',
          items: [
            { text: 'Overview', link: '/specification/' },
            { text: 'Introduction', link: '/specification/1-introduction' },
            { text: 'Archive Organization', link: '/specification/3-archive-organization' }
          ]
        },
        {
          text: 'Core Concepts',
          items: [
            { text: 'Overview', link: '/specification/2-core-concepts' },
            {
              text: 'Archive-Owned Vocabularies',
              link: '/specification/2-core-concepts#archive-owned-vocabularies'
            },
            {
              text: 'Entity Relationships',
              link: '/specification/2-core-concepts#entity-relationships'
            },
            { text: 'Data Types', link: '/specification/2-core-concepts#data-types' },
            {
              text: 'Properties',
              link: '/specification/2-core-concepts#properties-recording-conclusions'
            },
            {
              text: 'Assertions',
              link: '/specification/2-core-concepts#assertion-aware-data-model'
            },
            { text: 'Evidence Chain', link: '/specification/2-core-concepts#evidence-chain' },
            { text: 'Collaboration', link: '/specification/2-core-concepts#collaboration' }
          ]
        },
        {
          text: 'Entity Types',
          items: [
            { text: 'Overview', link: '/specification/4-entity-types/' },
            { text: 'Vocabularies', link: '/specification/4-entity-types/vocabularies' },
            { text: 'Person', link: '/specification/4-entity-types/person' },
            { text: 'Relationship', link: '/specification/4-entity-types/relationship' },
            { text: 'Event', link: '/specification/4-entity-types/event' },
            { text: 'Place', link: '/specification/4-entity-types/place' },
            { text: 'Source', link: '/specification/4-entity-types/source' },
            { text: 'Citation', link: '/specification/4-entity-types/citation' },
            { text: 'Assertion', link: '/specification/4-entity-types/assertion' },
            { text: 'Repository', link: '/specification/4-entity-types/repository' },
            { text: 'Media', link: '/specification/4-entity-types/media' },
            { text: 'Research Log', link: '/specification/4-entity-types/research-log' }
          ]
        },
        {
          text: 'Standard Vocabularies',
          link: '/specification/5-standard-vocabularies/'
        },
        {
          text: 'Glossary',
          link: '/specification/6-glossary'
        },
        {
          text: 'Schemas',
          items: [{ text: 'JSON Schemas', link: '/specification/schema/' }]
        }
      ],
      '/cli': [
        {
          text: 'CLI Tool',
          items: [
            { text: 'Overview', link: '/cli' },
            { text: 'Commands', link: '/cli/commands' }
          ]
        },
        {
          text: 'Archive Management',
          items: [
            { text: 'glx init', link: '/cli/glx_init' },
            { text: 'glx validate', link: '/cli/glx_validate' },
            { text: 'glx split', link: '/cli/glx_split' },
            { text: 'glx join', link: '/cli/glx_join' },
            { text: 'glx merge', link: '/cli/glx_merge' },
            { text: 'glx merge-persons', link: '/cli/glx_merge-persons' },
            { text: 'glx migrate', link: '/cli/glx_migrate' },
            { text: 'glx rename', link: '/cli/glx_rename' },
            { text: 'glx cache', link: '/cli/glx_cache' },
            { text: 'glx cache build', link: '/cli/glx_cache_build' },
            { text: 'glx cache clean', link: '/cli/glx_cache_clean' },
            { text: 'glx cache status', link: '/cli/glx_cache_status' }
          ]
        },
        {
          text: 'Import & Export',
          items: [
            { text: 'glx import', link: '/cli/glx_import' },
            { text: 'glx export', link: '/cli/glx_export' }
          ]
        },
        {
          text: 'Publishing',
          items: [
            { text: 'glx publish', link: '/cli/glx_publish' }
          ]
        },
        {
          text: 'Exploration',
          items: [
            { text: 'glx search', link: '/cli/glx_search' },
            { text: 'glx query', link: '/cli/glx_query' },
            { text: 'glx vitals', link: '/cli/glx_vitals' },
            { text: 'glx timeline', link: '/cli/glx_timeline' },
            { text: 'glx migrations', link: '/cli/glx_migrations' },
            { text: 'glx summary', link: '/cli/glx_summary' },
            { text: 'glx ancestors', link: '/cli/glx_ancestors' },
            { text: 'glx descendants', link: '/cli/glx_descendants' },
            { text: 'glx cite', link: '/cli/glx_cite' },
            { text: 'glx path', link: '/cli/glx_path' },
            { text: 'glx serve', link: '/cli/glx_serve' },
            { text: 'glx mcp', link: '/cli/glx_mcp' },
            { text: 'glx mcp serve', link: '/cli/glx_mcp_serve' },
            { text: 'MCP research guide', link: '/docs/mcp' }
          ]
        },
        {
          text: 'Data Entry',
          items: [
            { text: 'glx add', link: '/cli/glx_add' },
            { text: 'glx add person', link: '/cli/glx_add_person' },
            { text: 'glx add place', link: '/cli/glx_add_place' },
            { text: 'glx add event', link: '/cli/glx_add_event' },
            { text: 'glx add repository', link: '/cli/glx_add_repository' },
            { text: 'glx add source', link: '/cli/glx_add_source' },
            { text: 'glx add citation', link: '/cli/glx_add_citation' },
            { text: 'glx add relationship', link: '/cli/glx_add_relationship' },
            { text: 'glx add assertion', link: '/cli/glx_add_assertion' },
            { text: 'glx add research-log', link: '/cli/glx_add_research-log' },
            { text: 'glx add search', link: '/cli/glx_add_search' },
            { text: 'glx add study', link: '/cli/glx_add_study' },
            { text: 'glx set', link: '/cli/glx_set' },
            { text: 'glx set citation', link: '/cli/glx_set_citation' },
            { text: 'glx set research-log', link: '/cli/glx_set_research-log' },
            { text: 'glx census', link: '/cli/glx_census' },
            { text: 'glx census add', link: '/cli/glx_census_add' },
            { text: 'glx link', link: '/cli/glx_link' }
          ]
        },
        {
          text: 'Analysis',
          items: [
            { text: 'glx stats', link: '/cli/glx_stats' },
            { text: 'glx places', link: '/cli/glx_places' },
            { text: 'glx cluster', link: '/cli/glx_cluster' },
            { text: 'glx households', link: '/cli/glx_households' },
            { text: 'glx analyze', link: '/cli/glx_analyze' },
            { text: 'glx duplicates', link: '/cli/glx_duplicates' },
            { text: 'glx coverage', link: '/cli/glx_coverage' },
            { text: 'glx proof', link: '/cli/glx_proof' },
            { text: 'glx evidence', link: '/cli/glx_evidence' },
            { text: 'glx diff', link: '/cli/glx_diff' }
          ]
        },
        {
          text: 'Shell completion',
          items: [
            { text: 'glx completion', link: '/cli/glx_completion' }
          ]
        }
      ],
      '/guides/': [
        {
          text: 'User Guides',
          items: [
            { text: 'Hands-On CLI Guide', link: '/guides/hands-on-cli-guide' },
            { text: 'CLI Plugins', link: '/guides/cli-plugins' },
            { text: 'Best Practices', link: '/guides/best-practices' },
            { text: 'Git Workflow', link: '/guides/git-workflow' },
            { text: 'Migration from GEDCOM', link: '/guides/migration-from-gedcom' }
          ]
        }
      ],
      '/development/': [
        {
          text: 'Contributing',
          items: [
            { text: 'Contributing Guide', link: '/development/contributing' },
            { text: 'Code of Conduct', link: '/development/code-of-conduct' }
          ]
        },
        {
          text: 'Security & Compliance',
          items: [
            { text: 'Security Posture', link: '/development/security-posture' }
          ]
        }
      ],
      '/decisions/': [
        {
          text: 'Architecture Decisions',
          items: [
            { text: 'Overview', link: '/decisions/' },
            { text: 'ADR Template', link: '/decisions/0000-adr-template' },
            { text: 'ADR-0001: YAML file format', link: '/decisions/0001-yaml-file-format' },
            { text: 'ADR-0002: Evidence-first data model', link: '/decisions/0002-evidence-first-data-model' },
            { text: 'ADR-0003: Archive-owned vocabularies', link: '/decisions/0003-archive-owned-vocabularies' },
            { text: 'ADR-0004: Git-native archives', link: '/decisions/0004-git-native-archives' },
            { text: 'ADR-0005: Flexible entity IDs', link: '/decisions/0005-flexible-entity-ids' },
            { text: 'ADR-0006: go-glx library is pure', link: '/decisions/0006-go-glx-library-pure' },
            { text: 'ADR-0007: JSON Schema 2020-12', link: '/decisions/0007-json-schema-2020-12' }
          ]
        }
      ],
      '/examples/': [
        {
          text: 'Examples',
          items: [{ text: 'Overview', link: '/examples/' }]
        },
        {
          text: 'For Beginners',
          items: [
            { text: 'Minimal', link: '/examples/minimal/' },
            { text: 'Basic Family', link: '/examples/basic-family/' },
            { text: 'Complete Family ⭐', link: '/examples/complete-family/' }
          ]
        },
        {
          text: 'Real-World Scale',
          items: [
            { text: 'Westeros (ASOIAF)', link: '/examples/westeros/' }
          ]
        },
        {
          text: 'Advanced Concepts',
          items: [
            { text: 'Single-File Archives', link: '/examples/single-file/' },
            { text: 'Temporal Properties', link: '/examples/temporal-properties/' },
            { text: 'Participant Assertions', link: '/examples/participant-assertions/' },
            { text: 'Assertion Workflow', link: '/examples/assertion-workflow/' }
          ]
        }
      ]
    },

    // Social links
    socialLinks: [
      { icon: 'github', link: 'https://github.com/genealogix/glx' },
      { icon: 'discord', link: 'https://genealogix.io/discord' }
    ],

    // Footer
    footer: {
      message: 'Licensed under Apache License 2.0',
      copyright: 'Copyright © 2025-2026 Oracynth, Inc.'
    },

    // Edit link
    editLink: {
      pattern: 'https://github.com/genealogix/glx/edit/main/:path',
      text: 'Edit this page on GitHub'
    },

    // Last updated timestamp
    lastUpdated: {
      text: 'Last updated',
      formatOptions: {
        dateStyle: 'medium',
        timeStyle: 'short'
      }
    },

    // Search
    search: {
      provider: 'local'
    }
  }
}

export default defineConfig(({ command, mode }) => {
  // Cloudflare Pages invokes VitePress directly. Generate the same assets
  // for that build and local development, and let preview use the built files.
  if (command === 'build' || mode === 'development') {
    try {
      execFileSync(process.execPath, [path.resolve(__dirname, '../scripts/build-converter.mjs')], { stdio: 'inherit' })
    } catch (error) {
      // A published build must ship the converter, so it still fails. A docs
      // contributor without Go can preview every other page in development;
      // only the converter page's Convert button stops working.
      if (command === 'build') throw error
      console.warn(`The converter was not built (${error.message}). Install Go from go.mod to use /convert locally.`)
    }
  }
  return config
})
