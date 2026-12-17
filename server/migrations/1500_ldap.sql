-- L15 : Active Directory / LDAP.
CREATE TABLE ldap_settings (
    id              int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled         boolean NOT NULL DEFAULT false,
    url             text NOT NULL DEFAULT '',          -- ldaps://dc.exemple.local:636
    bind_dn         text NOT NULL DEFAULT '',
    bind_password_enc bytea,
    base_dn         text NOT NULL DEFAULT '',
    user_filter     text NOT NULL DEFAULT '(&(objectClass=user)(sAMAccountName=%s))',
    insecure_skip_verify boolean NOT NULL DEFAULT false,
    ca_pem          text NOT NULL DEFAULT ''
);
INSERT INTO ldap_settings DEFAULT VALUES;

CREATE TABLE ldap_group_mappings (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ad_group_dn text NOT NULL,
    role        text NOT NULL REFERENCES roles(name),
    all_groups  boolean NOT NULL DEFAULT false,
    group_ids   uuid[] NOT NULL DEFAULT '{}',
    priority    int NOT NULL DEFAULT 100
);
