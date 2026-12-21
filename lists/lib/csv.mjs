export const csvRow = (values) =>
  values.map((v) => /[",\r\n]/.test(String(v)) ? `"${String(v).replace(/"/g, '""')}"` : v).join(",");
