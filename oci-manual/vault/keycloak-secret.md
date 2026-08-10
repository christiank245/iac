# Keycloak secret creation

## Postgres

### create json config file

```bash
cat << 'EOF' > keycloak-secret.json
{
  "generationType": "PASSPHRASE",
  "generationTemplate": "SECRETS_DEFAULT_PASSWORD",
  "secretTemplate": "{\"username\": \"keycloak\", \"password\": \"%GENERATED_PASSPHRASE%\"}"
}
EOF
```

### create the secret in oci vault

```bash
export COMPARTMENT_ID=$(oci iam compartment list --name k8s|jq -r '.data.[0].id')
export VAULT_ID=$(oci kms management vault list -c ${COMPARTMENT_ID} --all|jq -r '.data[0].id')
export VAULT_MANAGEMENT_ENDPOINT=$(oci kms management vault get --vault-id $VAULT_ID --endpoint "https://kms.eu-frankfurt-1.oraclecloud.com" | jq -r '.data."management-endpoint"')
export KEY_ID=$(oci kms management key list -c $COMPARTMENT_ID --endpoint $VAULT_MANAGEMENT_ENDPOINT --all|jq -r '.data[0].id')
oci vault secret create-base64 \
  --compartment-id $COMPARTMENT_ID \
  --secret-name keycloak-postgres-credentials \
  --vault-id $VAULT_ID \
  --key-id $KEY_ID \
  --enable-auto-generation true \
  --secret-generation-context file://keycloak-secret.json \
```
