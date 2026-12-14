import type { IHelpContent } from '@/Core/Help/HelpTypes';

export const HelpContentEn: IHelpContent = {
  "Faq": [
    {
      "Id": "g1",
      "Title": "Getting started and signing in",
      "Entries": [
        {
          "Id": "g1-q1",
          "Title": "Where do I find the first setup link?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "A new server has no users. Dhow writes a one-time link to its log, and the link is valid for one hour. Look for the "
                },
                {
                  "Type": "code",
                  "Text": "setup_url"
                },
                {
                  "Type": "text",
                  "Text": " field:"
                }
              ]
            },
            {
              "Type": "code",
              "Text": "docker compose logs dhow | grep setup_url"
            },
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "If the hour has passed or you lost the link, restart Dhow to get a new one. The details are in "
                },
                {
                  "Type": "link",
                  "Doc": "install/troubleshooting.md#finding-the-setup-link",
                  "Kind": "doc",
                  "Text": "Finding the setup link"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g1-q2",
          "Title": "Why does sign-in succeed and then ask me to sign in again?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "The browser did not keep the session cookie. The usual causes:"
                }
              ]
            },
            {
              "Type": "list",
              "Ordered": false,
              "Items": [
                [
                  {
                    "Type": "text",
                    "Text": "You open Dhow over HTTP on an address other than "
                  },
                  {
                    "Type": "code",
                    "Text": "localhost"
                  },
                  {
                    "Type": "text",
                    "Text": ". The cookie needs HTTPS."
                  }
                ],
                [
                  {
                    "Type": "text",
                    "Text": "Dhow runs under a sub-path such as "
                  },
                  {
                    "Type": "code",
                    "Text": "/dhow/"
                  },
                  {
                    "Type": "text",
                    "Text": ". Give it its own domain name."
                  }
                ],
                [
                  {
                    "Type": "text",
                    "Text": "A reverse proxy rewrites the "
                  },
                  {
                    "Type": "code",
                    "Text": "Set-Cookie"
                  },
                  {
                    "Type": "text",
                    "Text": " header."
                  }
                ]
              ]
            },
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "The full explanation is in "
                },
                {
                  "Type": "link",
                  "Doc": "install/troubleshooting.md#sign-in-succeeds-but-you-are-not-signed-in",
                  "Kind": "doc",
                  "Text": "Sign-in succeeds but you are not signed in"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g1-q3",
          "Title": "Why does the audit log show the proxy's address for every user?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Dhow does not trust the proxy in front of it, so it records the address of the connection, which is the proxy. Add the proxy's address to "
                },
                {
                  "Type": "code",
                  "Text": "DHOW_TRUSTED_PROXIES"
                },
                {
                  "Type": "text",
                  "Text": " and restart Dhow. See "
                },
                {
                  "Type": "link",
                  "Doc": "install/reverse-proxy.md",
                  "Kind": "doc",
                  "Text": "Trusted proxies"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g1-q4",
          "Title": "How do I change the interface language or theme?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Language: press the language button in the top bar. Theme: open "
                },
                {
                  "Type": "strong",
                  "Text": "Preferences"
                },
                {
                  "Type": "text",
                  "Text": " from your account menu. Dhow saves the language and theme for your account, so you see them on any device."
                }
              ]
            }
          ]
        }
      ]
    },
    {
      "Id": "g2",
      "Title": "Runs and deployments",
      "Entries": [
        {
          "Id": "g2-q1",
          "Title": "Why do my runs stay in the queue?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "A queued run needs an active runner in the organization. The runner must have every label the run asks for, and it must support the run's isolation level. Open the run page to see why each runner cannot take it. If no runner fits, register one with the right labels. See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/jobs.md",
                  "Kind": "doc",
                  "Text": "Follow runs"
                },
                {
                  "Type": "text",
                  "Text": " and "
                },
                {
                  "Type": "link",
                  "Doc": "runner/register.md",
                  "Kind": "doc",
                  "Text": "Register a runner"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g2-q2",
          "Title": "What happens if a run waits for a long time?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "A run that is still waiting after 24 hours fails with the code "
                },
                {
                  "Type": "code",
                  "Text": "QUEUE_TIMEOUT"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g2-q3",
          "Title": "Why is a deployment waiting for approval?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "An environment with reviewers asks for approval before it deploys. A reviewer can approve or reject from the "
                },
                {
                  "Type": "strong",
                  "Text": "Deploy approvals"
                },
                {
                  "Type": "text",
                  "Text": " page, and every decision needs a second verification step. The person who started the run cannot approve it, unless an admin allows that. A request that nobody decides expires, and the deployment fails. See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/environments.md",
                  "Kind": "doc",
                  "Text": "Environments"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g2-q4",
          "Title": "Where do I find the log of a failed run?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Open the run from the "
                },
                {
                  "Type": "strong",
                  "Text": "Jobs"
                },
                {
                  "Type": "text",
                  "Text": " page. The run page shows why it failed in plain words, and the log of every attempt. You can search the log and download it. See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/jobs.md",
                  "Kind": "doc",
                  "Text": "Follow runs"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        }
      ]
    },
    {
      "Id": "g3",
      "Title": "Secrets and notifications",
      "Entries": [
        {
          "Id": "g3-q1",
          "Title": "Can I read a secret's value after I save it?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "No. Dhow stores a secret encrypted and never shows it again, even to the organization owner. If you forget the value, write a new one. See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/secrets.md",
                  "Kind": "doc",
                  "Text": "Secrets and variables"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        },
        {
          "Id": "g3-q2",
          "Title": "How do I fix a notification channel that stopped?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Dhow stops a channel after 10 failed attempts in a row, or when its owner leaves the organization. Read "
                },
                {
                  "Type": "code",
                  "Text": "DisabledReason"
                },
                {
                  "Type": "text",
                  "Text": " on the channel and fix the cause. Then an admin turns the channel on again by updating it with "
                },
                {
                  "Type": "code",
                  "Text": "Enable: true"
                },
                {
                  "Type": "text",
                  "Text": ". See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/notifications.md",
                  "Kind": "doc",
                  "Text": "Notifications"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        }
      ]
    },
    {
      "Id": "g4",
      "Title": "About Dhow",
      "Entries": [
        {
          "Id": "g4-q1",
          "Title": "How do I know which version I am using?",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Open the "
                },
                {
                  "Type": "strong",
                  "Text": "About Dhow"
                },
                {
                  "Type": "text",
                  "Text": " page. It shows the version, the server's health and checks, and the license. See "
                },
                {
                  "Type": "link",
                  "Doc": "guides/about-and-doctor.md",
                  "Kind": "doc",
                  "Text": "About Dhow and server checks"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        }
      ]
    }
  ],
  "Troubleshooting": [
    {
      "Id": "t1",
      "Title": "Sign-in succeeds but you are not signed in",
      "Body": [
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "The sign-in request answers "
            },
            {
              "Type": "code",
              "Text": "200"
            },
            {
              "Type": "text",
              "Text": ", yet the next page asks you to sign in again. The browser did not store the session cookie "
            },
            {
              "Type": "code",
              "Text": "__Host-dhow_session"
            },
            {
              "Type": "text",
              "Text": ". The browser's developer tools show the "
            },
            {
              "Type": "code",
              "Text": "Set-Cookie"
            },
            {
              "Type": "text",
              "Text": " header with a warning next to it."
            }
          ]
        },
        {
          "Type": "list",
          "Ordered": false,
          "Items": [
            [
              {
                "Type": "strong",
                "Text": "Plain HTTP."
              },
              {
                "Type": "text",
                "Text": " The cookie is always "
              },
              {
                "Type": "code",
                "Text": "Secure"
              },
              {
                "Type": "text",
                "Text": ", so browsers store it only over HTTPS, or on "
              },
              {
                "Type": "code",
                "Text": "http://localhost"
              },
              {
                "Type": "text",
                "Text": " and "
              },
              {
                "Type": "code",
                "Text": "http://127.0.0.1"
              },
              {
                "Type": "text",
                "Text": ", which Chrome and Firefox treat as secure. It is never stored over plain HTTP on another address, such as "
              },
              {
                "Type": "code",
                "Text": "http://192.168.1.20:8080"
              },
              {
                "Type": "text",
                "Text": ". Use the HTTPS address through the proxy."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "A sub-path."
              },
              {
                "Type": "text",
                "Text": " The "
              },
              {
                "Type": "code",
                "Text": "__Host-"
              },
              {
                "Type": "text",
                "Text": " prefix requires "
              },
              {
                "Type": "code",
                "Text": "Path=/"
              },
              {
                "Type": "text",
                "Text": ", so Dhow cannot work under "
              },
              {
                "Type": "code",
                "Text": "https://example.com/dhow/"
              },
              {
                "Type": "text",
                "Text": ". Give it its own host name."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "A shared domain."
              },
              {
                "Type": "text",
                "Text": " The cookie has no "
              },
              {
                "Type": "code",
                "Text": "Domain"
              },
              {
                "Type": "text",
                "Text": ", so it belongs to exactly the host that set it and is never shared with other sub-domains. That is by design. Open Dhow on the host name of "
              },
              {
                "Type": "code",
                "Text": "DHOW_PUBLIC_URL"
              },
              {
                "Type": "text",
                "Text": "."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "A proxy that changes cookies."
              },
              {
                "Type": "text",
                "Text": " Remove any "
              },
              {
                "Type": "code",
                "Text": "proxy_cookie_path"
              },
              {
                "Type": "text",
                "Text": ", "
              },
              {
                "Type": "code",
                "Text": "proxy_cookie_domain"
              },
              {
                "Type": "text",
                "Text": " or "
              },
              {
                "Type": "code",
                "Text": "proxy_cookie_flags"
              },
              {
                "Type": "text",
                "Text": " in nginx, or any rule that rewrites "
              },
              {
                "Type": "code",
                "Text": "Set-Cookie"
              },
              {
                "Type": "text",
                "Text": " in other proxies, for the Dhow site."
              }
            ]
          ]
        }
      ]
    },
    {
      "Id": "t2",
      "Title": "The audit log shows the proxy's address for everyone",
      "Body": [
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "The sign-in events in the audit log and the "
            },
            {
              "Type": "code",
              "Text": "client_ip"
            },
            {
              "Type": "text",
              "Text": " field in the server log show the same address, such as "
            },
            {
              "Type": "code",
              "Text": "127.0.0.1"
            },
            {
              "Type": "text",
              "Text": " or "
            },
            {
              "Type": "code",
              "Text": "172.18.0.1"
            },
            {
              "Type": "text",
              "Text": ", for every user. Dhow does not trust the proxy in front of it, so it uses the address of the connection, which is the proxy."
            }
          ]
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "Add the proxy's address, as Dhow sees it, to "
            },
            {
              "Type": "code",
              "Text": "DHOW_TRUSTED_PROXIES"
            },
            {
              "Type": "text",
              "Text": " and restart Dhow. "
            },
            {
              "Type": "link",
              "Doc": "install/reverse-proxy.md#trusted-proxies",
              "Kind": "doc",
              "Text": "Trusted proxies"
            },
            {
              "Type": "text",
              "Text": " has the value for each setup. With the Compose stack and a proxy on the host, it is the Docker bridge gateway, not "
            },
            {
              "Type": "code",
              "Text": "127.0.0.1"
            },
            {
              "Type": "text",
              "Text": "."
            }
          ]
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "If the address shown belongs to a CDN such as Cloudflare, add the CDN's ranges too, see "
            },
            {
              "Type": "link",
              "Doc": "install/reverse-proxy.md#a-chain-of-proxies-cloudflare-in-front-of-nginx",
              "Kind": "doc",
              "Text": "A chain of proxies"
            },
            {
              "Type": "text",
              "Text": "."
            }
          ]
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "Events written before the fix keep the address they were recorded with: the audit log cannot be changed."
            }
          ]
        }
      ]
    },
    {
      "Id": "t3",
      "Title": "Nobody can sign in, even with the right password",
      "Body": [
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "Every sign-in answers "
            },
            {
              "Type": "code",
              "Text": "INVALID_CREDENTIALS"
            },
            {
              "Type": "text",
              "Text": " with a "
            },
            {
              "Type": "code",
              "Text": "Retry-After"
            },
            {
              "Type": "text",
              "Text": " header, for every user at the same time. Dhow throttles failed sign-ins per account and per client address: after 20 failures from one address, that address is locked for 30 seconds, and each further failure doubles the lock up to 15 minutes."
            }
          ]
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "When "
            },
            {
              "Type": "code",
              "Text": "DHOW_TRUSTED_PROXIES"
            },
            {
              "Type": "text",
              "Text": " is missing the proxy, all users share the proxy's address, so a few people mistyping their passwords lock out everybody. Check the server log: if every "
            },
            {
              "Type": "code",
              "Text": "POST /api/v1/sessions"
            },
            {
              "Type": "text",
              "Text": " line has the same "
            },
            {
              "Type": "code",
              "Text": "client_ip"
            },
            {
              "Type": "text",
              "Text": ", fix "
            },
            {
              "Type": "code",
              "Text": "DHOW_TRUSTED_PROXIES"
            },
            {
              "Type": "text",
              "Text": " as in "
            },
            {
              "Type": "link",
              "Doc": "install/troubleshooting.md#the-audit-log-shows-the-proxys-address-for-everyone",
              "Kind": "doc",
              "Text": "the previous section"
            },
            {
              "Type": "text",
              "Text": " and restart Dhow. The lock on the proxy's address then no longer applies to anyone. Locks on single accounts, after 5 failures for the same account, stay until they expire. Every lock expires within 15 minutes, and attempts made while a lock is active never extend it."
            }
          ]
        }
      ]
    },
    {
      "Id": "t4",
      "Title": "429 RATE_LIMITED on sign-in pages or invitations",
      "Body": [
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "The answer carries "
            },
            {
              "Type": "code",
              "Text": "Retry-After"
            },
            {
              "Type": "text",
              "Text": ", the seconds until the counter starts again. Dhow limits the public sign-in routes per client network and invitations per member and per organization, see "
            },
            {
              "Type": "link",
              "Doc": "install/configuration.md#rate-limits",
              "Kind": "doc",
              "Text": "Rate limits"
            },
            {
              "Type": "text",
              "Text": "."
            }
          ]
        },
        {
          "Type": "list",
          "Ordered": false,
          "Items": [
            [
              {
                "Type": "strong",
                "Text": "Everyone gets it at once."
              },
              {
                "Type": "text",
                "Text": " All users probably share one address: fix "
              },
              {
                "Type": "code",
                "Text": "DHOW_TRUSTED_PROXIES"
              },
              {
                "Type": "text",
                "Text": " as in "
              },
              {
                "Type": "link",
                "Doc": "install/troubleshooting.md#the-audit-log-shows-the-proxys-address-for-everyone",
                "Kind": "doc",
                "Text": "The audit log shows the proxy's address for everyone"
              },
              {
                "Type": "text",
                "Text": "."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "A large office behind one NAT."
              },
              {
                "Type": "text",
                "Text": " Raise "
              },
              {
                "Type": "code",
                "Text": "DHOW_RATE_LIMIT_PUBLIC"
              },
              {
                "Type": "text",
                "Text": " and restart Dhow."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "Inviting a whole team."
              },
              {
                "Type": "text",
                "Text": " Raise "
              },
              {
                "Type": "code",
                "Text": "DHOW_RATE_LIMIT_INVITES_USER"
              },
              {
                "Type": "text",
                "Text": " and "
              },
              {
                "Type": "code",
                "Text": "DHOW_RATE_LIMIT_INVITES_ORG"
              },
              {
                "Type": "text",
                "Text": ", or wait for the next hour. An invitation that answers "
              },
              {
                "Type": "code",
                "Text": "INVITATION_SEND_LIMIT"
              },
              {
                "Type": "text",
                "Text": " was sent 5 times: revoke it and invite again."
              }
            ]
          ]
        }
      ]
    },
    {
      "Id": "t5",
      "Title": "Finding the setup link",
      "Body": [
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "A new instance has no users. At every start without an owner, Dhow logs a one-time link that is valid for one hour:"
            }
          ]
        },
        {
          "Type": "code",
          "Text": "docker compose logs dhow | grep setup_url"
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "text",
              "Text": "Without Compose, look for the "
            },
            {
              "Type": "code",
              "Text": "setup_url"
            },
            {
              "Type": "text",
              "Text": " field in the server's output. The link is "
            },
            {
              "Type": "code",
              "Text": "DHOW_PUBLIC_URL"
            },
            {
              "Type": "text",
              "Text": " followed by "
            },
            {
              "Type": "code",
              "Text": "/setup#"
            },
            {
              "Type": "text",
              "Text": " and the token, so it only works if the public URL is right and the proxy is in place."
            }
          ]
        },
        {
          "Type": "list",
          "Ordered": false,
          "Items": [
            [
              {
                "Type": "strong",
                "Text": "The hour is over, or the link is lost."
              },
              {
                "Type": "text",
                "Text": " Restart Dhow, for example with "
              },
              {
                "Type": "code",
                "Text": "docker compose restart dhow"
              },
              {
                "Type": "text",
                "Text": ", to get a new link. The old one stops working at once."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "SETUP_TOKEN_INVALID."
              },
              {
                "Type": "text",
                "Text": " The link has expired, was replaced by a newer one, or was copied without the part after "
              },
              {
                "Type": "code",
                "Text": "#"
              },
              {
                "Type": "text",
                "Text": "."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "SETUP_COMPLETED."
              },
              {
                "Type": "text",
                "Text": " Setup is done and the link is gone for good. Sign in with the owner account."
              }
            ],
            [
              {
                "Type": "strong",
                "Text": "No setup_url line at all."
              },
              {
                "Type": "text",
                "Text": " The instance already has an owner, so there is nothing to set up."
              }
            ]
          ]
        },
        {
          "Type": "paragraph",
          "Inline": [
            {
              "Type": "link",
              "Doc": "install/compose.md#create-the-first-owner",
              "Kind": "doc",
              "Text": "Create the first owner"
            },
            {
              "Type": "text",
              "Text": " describes the setup page and the equivalent API call."
            }
          ]
        }
      ]
    }
  ],
  "Releases": [
    {
      "Version": "0.1.0",
      "Title": "Dhow 0.1.0",
      "Sections": [
        {
          "Kind": "highlights",
          "Title": "Highlights",
          "Body": [
            {
              "Type": "list",
              "Ordered": false,
              "Items": [
                [
                  {
                    "Type": "strong",
                    "Text": "The first beta."
                  },
                  {
                    "Type": "text",
                    "Text": " Dhow is a secure continuous deployment (CD) platform that you install on your own server. This is a public beta, and it is not ready for critical work yet."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Install."
                  },
                  {
                    "Type": "text",
                    "Text": " Docker Compose, a binary with systemd, or the interactive installer "
                  },
                  {
                    "Type": "code",
                    "Text": "dhow-server install"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Identity."
                  },
                  {
                    "Type": "text",
                    "Text": " Password, TOTP, passkeys and OIDC, organizations, teams and roles, and an append-only audit log."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Pipelines."
                  },
                  {
                    "Type": "text",
                    "Text": " A "
                  },
                  {
                    "Type": "code",
                    "Text": ".dhow.yml"
                  },
                  {
                    "Type": "text",
                    "Text": " file in your repository, the "
                  },
                  {
                    "Type": "code",
                    "Text": "dhow lint"
                  },
                  {
                    "Type": "text",
                    "Text": " command to check it, and steps that run on isolated runners."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Environments and secrets."
                  },
                  {
                    "Type": "text",
                    "Text": " Protection rules and deployment approvals, and encrypted secrets that you write and never read back."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Deployment."
                  },
                  {
                    "Type": "text",
                    "Text": " Atomic releases to one server or a group of servers over SSH, or to Docker Compose, with health checks and automatic rollback."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Connections."
                  },
                  {
                    "Type": "text",
                    "Text": " A public Git repository, a GitHub App, GitLab, and receiving an artifact from an outside CI."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "The interface."
                  },
                  {
                    "Type": "text",
                    "Text": " Arabic first and right to left, with notifications (email, webhook, Slack, Discord and Telegram), a log viewer and help inside the app."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Backup."
                  },
                  {
                    "Type": "text",
                    "Text": " An encrypted backup with the "
                  },
                  {
                    "Type": "code",
                    "Text": "dhow-server backup"
                  },
                  {
                    "Type": "text",
                    "Text": " command, and a full restore."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Updates."
                  },
                  {
                    "Type": "text",
                    "Text": " A signed check about every 6 hours, an "
                  },
                  {
                    "Type": "strong",
                    "Text": "Update now"
                  },
                  {
                    "Type": "text",
                    "Text": " button on a systemd install, and an automatic rollback if the health check fails."
                  }
                ]
              ]
            }
          ]
        },
        {
          "Kind": "security",
          "Title": "Security fixes",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "None. This is the first release."
                }
              ]
            },
            {
              "Type": "heading",
              "Text": "Security notes"
            },
            {
              "Type": "list",
              "Ordered": false,
              "Items": [
                [
                  {
                    "Type": "strong",
                    "Text": "Signed updates."
                  },
                  {
                    "Type": "text",
                    "Text": " The server verifies the TUF signature before it shows any update, and the updater stops at any file that does not match the signed length and hash. The details are in "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/updates.md",
                    "Kind": "doc",
                    "Text": "The update check"
                  },
                  {
                    "Type": "text",
                    "Text": " and "
                  },
                  {
                    "Type": "link",
                    "Doc": "security/release-keys.md",
                    "Kind": "doc",
                    "Text": "Release keys"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Internal review only."
                  },
                  {
                    "Type": "text",
                    "Text": " Independent internal reviews with a clean context reviewed the code, and there was no external review and no external penetration test. The decision is written in the "
                  },
                  {
                    "Type": "link",
                    "Doc": "security-model.md",
                    "Kind": "doc",
                    "Text": "Security model"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Accepted risks."
                  },
                  {
                    "Type": "text",
                    "Text": " Every risk that was accepted or deferred has its reason written in section 16 of the "
                  },
                  {
                    "Type": "link",
                    "Doc": "security-model.md",
                    "Kind": "doc",
                    "Text": "Security model"
                  },
                  {
                    "Type": "text",
                    "Text": ", including the single "
                  },
                  {
                    "Type": "code",
                    "Text": "targets"
                  },
                  {
                    "Type": "text",
                    "Text": " key for updates."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Reporting."
                  },
                  {
                    "Type": "text",
                    "Text": " If you find a security problem, do not open a public issue. Follow "
                  },
                  {
                    "Type": "link",
                    "Doc": "community.md",
                    "Kind": "doc",
                    "Text": "Community and support"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ]
              ]
            }
          ]
        },
        {
          "Kind": "actions",
          "Title": "Actions required",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "There is no upgrade from an earlier release, because this is the first one. Start with these steps:"
                }
              ]
            },
            {
              "Type": "list",
              "Ordered": true,
              "Items": [
                [
                  {
                    "Type": "text",
                    "Text": "Choose an install method: "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/compose.md",
                    "Kind": "doc",
                    "Text": "Docker Compose"
                  },
                  {
                    "Type": "text",
                    "Text": ", which is the default, a "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/binary-systemd.md",
                    "Kind": "doc",
                    "Text": "binary with systemd"
                  },
                  {
                    "Type": "text",
                    "Text": ", or the "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/installer.md",
                    "Kind": "doc",
                    "Text": "interactive installer"
                  },
                  {
                    "Type": "text",
                    "Text": ". And check the "
                  },
                  {
                    "Type": "link",
                    "Doc": "requirements.md",
                    "Kind": "doc",
                    "Text": "hardware requirements"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "text",
                    "Text": "Copy "
                  },
                  {
                    "Type": "code",
                    "Text": "DHOW_SECRET_KEY"
                  },
                  {
                    "Type": "text",
                    "Text": ", the keyring and the backup key to a place other than the server machine, and try a restore once. See "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/backup.md",
                    "Kind": "doc",
                    "Text": "Backup and restore"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "text",
                    "Text": "If the server has no internet connection, set "
                  },
                  {
                    "Type": "code",
                    "Text": "DHOW_UPDATE_CHECK=off"
                  },
                  {
                    "Type": "text",
                    "Text": ". If you want to update with the button, use a systemd install. See "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/upgrades.md",
                    "Kind": "doc",
                    "Text": "Upgrades and rolling back"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Old audit events are deleted."
                  },
                  {
                    "Type": "text",
                    "Text": " Events older than "
                  },
                  {
                    "Type": "code",
                    "Text": "DHOW_AUDIT_RETENTION_DAYS"
                  },
                  {
                    "Type": "text",
                    "Text": " (90 days by default) are deleted for good after the upgrade, and only a backup can bring them back. To keep more, set the variable to a larger value (up to 3650) before upgrading. See "
                  },
                  {
                    "Type": "link",
                    "Doc": "install/configuration.md",
                    "Kind": "doc",
                    "Text": "Configuration"
                  },
                  {
                    "Type": "text",
                    "Text": " and the "
                  },
                  {
                    "Type": "link",
                    "Doc": "security-model.md#9-audit",
                    "Kind": "doc",
                    "Text": "security model"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ]
              ]
            },
            {
              "Type": "heading",
              "Text": "Known limits"
            },
            {
              "Type": "list",
              "Ordered": false,
              "Items": [
                [
                  {
                    "Type": "strong",
                    "Text": "GitHub and GitLab."
                  },
                  {
                    "Type": "text",
                    "Text": " Both integrations were built and reviewed internally, and have not yet been tried on the real GitHub and GitLab."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "The network."
                  },
                  {
                    "Type": "text",
                    "Text": " The real DNS, Cloudflare and IPv6 were not tried before this release."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Runners."
                  },
                  {
                    "Type": "text",
                    "Text": " Supported on Debian and Ubuntu. SELinux in enforcing mode is not supported."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Updating with the button."
                  },
                  {
                    "Type": "text",
                    "Text": " It works on a systemd install only. On Compose the page shows the upgrade commands for you to run yourself. The policy in this release is notify only, and nothing is installed automatically."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Moving from Deploy Center."
                  },
                  {
                    "Type": "text",
                    "Text": " There is no migration tool. Move a project by hand."
                  }
                ],
                [
                  {
                    "Type": "strong",
                    "Text": "Not built yet."
                  },
                  {
                    "Type": "text",
                    "Text": " Business and Enterprise features, Kubernetes and Static/CDN and SFTP targets, Bitbucket, and the OIDC issuer for workloads. See the "
                  },
                  {
                    "Type": "link",
                    "Doc": "roadmap.md",
                    "Kind": "doc",
                    "Text": "roadmap"
                  },
                  {
                    "Type": "text",
                    "Text": "."
                  }
                ]
              ]
            }
          ]
        },
        {
          "Kind": "deprecations",
          "Title": "Deprecations",
          "Body": [
            {
              "Type": "paragraph",
              "Inline": [
                {
                  "Type": "text",
                  "Text": "Nothing is deprecated yet. The compatibility rules for the API and the "
                },
                {
                  "Type": "code",
                  "Text": ".dhow.yml"
                },
                {
                  "Type": "text",
                  "Text": " file between releases are in "
                },
                {
                  "Type": "link",
                  "Doc": "install/upgrades.md",
                  "Kind": "doc",
                  "Text": "Upgrades and rolling back"
                },
                {
                  "Type": "text",
                  "Text": "."
                }
              ]
            }
          ]
        }
      ]
    }
  ]
};
