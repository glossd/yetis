const fs = require('node:fs');

let mySecretEnvVar = null
try {
    const content = fs.readFileSync(3, 'utf8');
    const secretData = JSON.parse(content);
    mySecretEnvVar = secretData.MY_SECRET_ENV_VAR
} catch (err) {
    process.exit(1)
}