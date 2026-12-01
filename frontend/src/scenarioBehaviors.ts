export const behaviors = {
  always: "Always return",
  failFirst: "Fail first N attempts",
  failAfter: "Fail after N attempts",
  sequence: "Response sequence",
  javascript: "Custom",
};

export const defaultRequestInterceptor = "return request;";
export const defaultResponseInterceptor = "return response;";
