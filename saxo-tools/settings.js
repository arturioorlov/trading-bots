function required(name) {
  const value = process.env[name];
  if (!value) throw new Error('Missing environment setting ' + name);
  return value;
}

function database() {
  const { Pool } = require('pg');
  return new Pool({ connectionString: required('DATABASE_URL') });
}

module.exports = { required, database };
